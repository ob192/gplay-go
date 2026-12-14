package auth

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/ob192/gplay-go/internal/device"
	"github.com/ob192/gplay-go/internal/secret"
)

// Live tests talk to Google. They run only with GPLAY_LIVE=1 and a throwaway
// account:
//
//	GPLAY_EMAIL        account email (required)
//	GPLAY_AAS_TOKEN    AAS token, for TestLiveAuthToken
//	GPLAY_OAUTH_TOKEN  one-time OAuth token, for TestLiveAASToken (consumes it)
//	GPLAY_GSF_ID       optional device ID from check-in, hex
//	GPLAY_DEVICE       optional profile name (default px_9a)
func liveEnv(t *testing.T, need ...string) map[string]string {
	t.Helper()
	if os.Getenv("GPLAY_LIVE") != "1" {
		t.Skip("set GPLAY_LIVE=1 to run tests against Google")
	}
	env := map[string]string{}
	for _, k := range append([]string{"GPLAY_EMAIL"}, need...) {
		v := os.Getenv(k)
		if v == "" {
			t.Skipf("%s not set", k)
		}
		env[k] = v
	}
	env["GPLAY_GSF_ID"] = os.Getenv("GPLAY_GSF_ID")
	env["GPLAY_DEVICE"] = os.Getenv("GPLAY_DEVICE")
	return env
}

func TestLiveAASToken(t *testing.T) {
	env := liveEnv(t, "GPLAY_OAUTH_TOKEN")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	res, err := (&Client{}).AASToken(ctx, env["GPLAY_EMAIL"], secret.New(env["GPLAY_OAUTH_TOKEN"]))
	if err != nil {
		t.Fatal(err)
	}
	// Printed redacted; save the real value with a TokenStore, not from logs.
	t.Logf("got AAS token %v", res.AASToken)
}

func TestLiveAuthToken(t *testing.T) {
	env := liveEnv(t, "GPLAY_AAS_TOKEN")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	set, err := device.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	name := env["GPLAY_DEVICE"]
	if name == "" {
		name = device.DefaultName
	}
	p, err := set.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	var gsf int64
	if h := env["GPLAY_GSF_ID"]; h != "" {
		u, err := strconv.ParseUint(h, 16, 64)
		if err != nil {
			t.Fatalf("GPLAY_GSF_ID is not hex")
		}
		gsf = int64(u) //nolint:gosec // GSF IDs use all 64 bits
	}

	res, err := (&Client{}).AuthToken(ctx, AuthRequest{
		Email: env["GPLAY_EMAIL"], AASToken: secret.New(env["GPLAY_AAS_TOKEN"]), Profile: p, GSFID: gsf,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("got auth token %v, expiry %v", res.AuthToken, res.Expiry)
}
