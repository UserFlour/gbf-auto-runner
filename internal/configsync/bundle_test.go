package configsync

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	in := Bundle{
		Bookmarks:  json.RawMessage(`{"data":[{"name":"首页","url":"#mypage","index":1}],"config":{"position":"left"}}`),
		Plan:       json.RawMessage(`{"folders":[],"tasks":[{"id":"t1","name":"武极","questUrl":"https://game.granbluefantasy.jp/#quest/supporter/305661/1","enabled":true,"count":3}]}`),
		Assist:     json.RawMessage(`{"targetCount":10,"minBossHP":30,"maxMembers":10,"maxBP":2,"battleMode":"finish","exitAfterTurns":2}`),
		UISettings: json.RawMessage(`{"zoom":1.15,"brightness":0.95,"notifyEnabled":true,"notifySound":true,"notifyToast":true,"notifyBringFront":false}`),
	}

	code, err := Encode(in)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if !strings.HasPrefix(code, Prefix) {
		t.Fatalf("expected prefix %q, got %q", Prefix, code)
	}

	// Simulate line breaks / spaces inserted by chat apps.
	wrapped := "  " + code[:24] + "\n" + code[24:60] + " \r\n " + code[60:] + "  "
	out, err := Decode(wrapped)
	if err != nil {
		t.Fatalf("Decode wrapped string failed: %v", err)
	}
	if out.Version != CurrentVersion {
		t.Fatalf("expected version %d, got %d", CurrentVersion, out.Version)
	}
	if !strings.Contains(string(out.Plan), "武极") || !strings.Contains(string(out.Bookmarks), "首页") {
		t.Fatalf("decoded bundle missing expected content: %+v", out)
	}

	// Also verify raw JSON input works.
	rawOut, err := Decode(`{"v":1,"assist":{"targetCount":5}}`)
	if err != nil {
		t.Fatalf("Decode raw JSON failed: %v", err)
	}
	if !strings.Contains(string(rawOut.Assist), `"targetCount":5`) {
		t.Fatalf("unexpected raw JSON decode: %s", string(rawOut.Assist))
	}
}
