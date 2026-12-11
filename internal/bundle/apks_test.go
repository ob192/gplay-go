package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteAPKS(t *testing.T) {
	dir := t.TempDir()
	base := bytes.Repeat([]byte("BASE"), 5000)
	split := []byte("split bytes \x00\xff")
	must(t, os.WriteFile(filepath.Join(dir, "p.apk"), base, 0o600))
	must(t, os.WriteFile(filepath.Join(dir, "p.config.arm64_v8a.apk"), split, 0o600))
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	entries := []Entry{
		{Name: "base.apk", Path: filepath.Join(dir, "p.apk")},
		{Name: "split_config.arm64_v8a.apk", Path: filepath.Join(dir, "p.config.arm64_v8a.apk")},
	}
	out := filepath.Join(dir, "p-12.apks")
	app := App{Package: "org.example.p", Label: "P", VersionName: "1.2", VersionCode: 12}
	must(t, WriteAPKS(out, app, entries, now))

	zr, err := zip.OpenReader(out)
	must(t, err)
	defer func() { _ = zr.Close() }()
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.Method != zip.Store {
			t.Errorf("%s is compressed; SAI stores every entry", f.Name)
		}
		if f.Flags&0x8 != 0 {
			t.Errorf("%s uses a data descriptor", f.Name)
		}
	}
	if len(names) != 3 || names[0] != MetaFile || names[1] != "base.apk" || names[2] != "split_config.arm64_v8a.apk" {
		t.Fatalf("entries = %v", names)
	}
	for i, want := range [][]byte{base, split} {
		if got := read(t, zr.File[i+1]); !bytes.Equal(got, want) {
			t.Errorf("%s is not byte-identical to the downloaded file", zr.File[i+1].Name)
		}
	}

	var raw map[string]any
	must(t, json.Unmarshal(read(t, zr.File[0]), &raw))
	want := map[string]any{
		"meta_version": 2.0, "package": "org.example.p", "label": "P", "version_name": "1.2",
		"version_code": 12.0, "export_timestamp": float64(now.UnixMilli()), "split_apk": true,
	}
	for k, v := range want {
		if raw[k] != v {
			t.Errorf("meta %s = %v, want %v", k, raw[k], v)
		}
	}
	comps, _ := raw["backup_components"].([]any)
	if len(comps) != 1 || comps[0].(map[string]any)["type"] != "apk_files" ||
		comps[0].(map[string]any)["size"] != float64(len(base)+len(split)) {
		t.Errorf("backup_components = %v", raw["backup_components"])
	}
	if _, ok := raw["min_sdk"]; ok {
		t.Error("unknown min_sdk must be omitted, as Gson omits nulls")
	}

	// Same inputs and clock give the same bytes.
	out2 := filepath.Join(dir, "again.apks")
	must(t, WriteAPKS(out2, app, entries, now))
	a, _ := os.ReadFile(out)
	b, _ := os.ReadFile(out2)
	if !bytes.Equal(a, b) {
		t.Error("bundle output is not deterministic")
	}
}

func TestWriteAPKSErrors(t *testing.T) {
	dir := t.TempDir()
	if err := WriteAPKS(filepath.Join(dir, "x.apks"), App{}, nil, time.Now()); err == nil {
		t.Error("empty bundle accepted")
	}
	err := WriteAPKS(filepath.Join(dir, "x.apks"), App{}, []Entry{{Name: "base.apk", Path: filepath.Join(dir, "missing")}}, time.Now())
	if err == nil {
		t.Error("missing file accepted")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*")); len(left) != 0 {
		t.Errorf("files left after failure: %v", left)
	}
}

func read(t *testing.T, f *zip.File) []byte {
	t.Helper()
	r, err := f.Open()
	must(t, err)
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	must(t, err)
	return b
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
