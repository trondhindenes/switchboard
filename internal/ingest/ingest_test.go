package ingest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	body := []byte(`{"events":[]}`)
	if !VerifySignature("s3cret", body, sign("s3cret", body)) {
		t.Fatal("valid signature rejected")
	}
	if VerifySignature("s3cret", body, sign("other", body)) {
		t.Fatal("wrong secret accepted")
	}
	if VerifySignature("s3cret", []byte(`{"events":[1]}`), sign("s3cret", body)) {
		t.Fatal("tampered body accepted")
	}
	if VerifySignature("s3cret", body, "") {
		t.Fatal("missing signature accepted")
	}
}

func TestUnixToTime(t *testing.T) {
	sec := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	if got := unixToTime(sec.Unix()); !got.Equal(sec) {
		t.Fatalf("seconds: %v", got)
	}
	if got := unixToTime(sec.UnixMilli()); !got.Equal(sec) {
		t.Fatalf("millis: %v", got)
	}
}
