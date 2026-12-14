// Package bundle wraps downloaded APKs into one archive without touching
// their bytes.
//
// Format: SAI (Split APKs Installer, github.com/Aefyr/SAI, GPL-3.0) ".apks"
// backup, as written by ApksSingleBackupTaskExecutor and read by
// SaiAppMetaExtractor at commit 55505d23:
//   - a zip whose entries are all STORED (no compression, no data descriptor);
//   - "meta.sai_v2.json" first: the SaiExportedAppMeta2 JSON (Gson field names);
//   - then each APK under its file name (SAI uses the on-device names
//     base.apk and split_<name>.apk).
//
// SAI also writes a v1 meta and an icon; its reader needs neither.
//
// Module: leaf. Depends on nothing else in this repository.
// API: WriteAPKS, App, Entry.
package bundle

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"time"
)

// MetaFile is SAI's v2 metadata entry name (SaiExportedAppMeta2.META_FILE).
const MetaFile = "meta.sai_v2.json"

// componentAPKFiles is StandardComponentTypes.TYPE_APK_FILES.
const componentAPKFiles = "apk_files"

// Meta is SaiExportedAppMeta2. Nullable fields are omitted like Gson does.
type Meta struct {
	MetaVersion      int64       `json:"meta_version"`
	Package          string      `json:"package"`
	Label            string      `json:"label"`
	VersionName      string      `json:"version_name"`
	VersionCode      int64       `json:"version_code"`
	ExportTimestamp  int64       `json:"export_timestamp"` // Unix milliseconds
	MinSDK           *int64      `json:"min_sdk,omitempty"`
	TargetSDK        *int64      `json:"target_sdk,omitempty"`
	BackupComponents []Component `json:"backup_components,omitempty"`
	SplitAPK         bool        `json:"split_apk"`
}

// Component is SaiExportedAppMeta2.BackupComponent.
type Component struct {
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// App describes what is being bundled.
type App struct {
	Package     string
	Label       string
	VersionName string
	VersionCode int64
}

// Entry is one APK: its name inside the archive and its file on disk.
type Entry struct {
	Name string // e.g. "base.apk", "split_config.arm64_v8a.apk"
	Path string
}

// WriteAPKS writes the archive to path atomically (temp file + rename).
// entries[0] must be the base APK. now sets export_timestamp and entry times.
func WriteAPKS(path string, app App, entries []Entry, now time.Time) (err error) {
	if len(entries) == 0 {
		return errors.New("bundle: no APKs to bundle")
	}
	var total int64
	for _, e := range entries {
		info, err := os.Stat(e.Path)
		if err != nil {
			return fmt.Errorf("bundle: %w", err)
		}
		total += info.Size()
	}
	meta := Meta{
		MetaVersion: 2, Package: app.Package, Label: app.Label,
		VersionName: app.VersionName, VersionCode: app.VersionCode,
		ExportTimestamp:  now.UnixMilli(),
		BackupComponents: []Component{{Type: componentAPKFiles, Size: total}},
		SplitAPK:         len(entries) > 1,
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("bundle: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	zw := zip.NewWriter(tmp)
	if err := storeBytes(zw, MetaFile, metaJSON, now); err != nil {
		return err
	}
	for _, e := range entries {
		if err := storeFile(zw, e, now); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { //nolint:gosec // APKs are not secret
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func storeBytes(zw *zip.Writer, name string, b []byte, t time.Time) error {
	w, err := zw.CreateRaw(storedHeader(name, crc32.ChecksumIEEE(b), int64(len(b)), t))
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// storeFile writes e uncompressed. CRC and size go into the local header
// (CreateRaw), so readers that stream the zip never meet a data descriptor.
func storeFile(zw *zip.Writer, e Entry, t time.Time) error {
	f, err := os.Open(e.Path)
	if err != nil {
		return fmt.Errorf("bundle: %w", err)
	}
	defer func() { _ = f.Close() }()
	crc := crc32.NewIEEE()
	size, err := io.Copy(crc, f)
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w, err := zw.CreateRaw(storedHeader(e.Name, crc.Sum32(), size, t))
	if err != nil {
		return err
	}
	n, err := io.Copy(w, f)
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("bundle: %s changed while bundling", e.Name)
	}
	return nil
}

func storedHeader(name string, crc uint32, size int64, t time.Time) *zip.FileHeader {
	h := &zip.FileHeader{
		Name:               name,
		Method:             zip.Store,
		CRC32:              crc,
		CompressedSize64:   uint64(size), //nolint:gosec // size from Stat/Copy, never negative
		UncompressedSize64: uint64(size), //nolint:gosec // as above
		Modified:           t.UTC(),
	}
	h.SetMode(0o644)
	return h
}
