package media

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSignedVideoURLsBindUploadsAndProtectPlayback(t *testing.T) {
	store, err := NewStore(t.TempDir(), 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	path := "/media/550e8400-e29b-41d4-a716-446655440000.mp4"

	uploadURL, err := store.SignUploadURL(path, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	parsedUpload, err := url.Parse(uploadURL)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.NormalizeVideoURL(uploadURL, "user-1"); err != nil || got != path {
		t.Fatalf("NormalizeVideoURL() = %q, %v; want %q", got, err, path)
	}
	if _, err := store.NormalizeVideoURL(uploadURL, "user-2"); err == nil {
		t.Fatal("NormalizeVideoURL accepted a different upload owner")
	}
	if parsedUpload.Query().Get("subject") != "user-1" {
		t.Fatalf("upload subject = %q", parsedUpload.Query().Get("subject"))
	}

	playbackURL, err := store.SignVideoURL(path)
	if err != nil {
		t.Fatal(err)
	}
	parsedPlayback, err := url.Parse(playbackURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsedPlayback.Query().Has("subject") || !store.VerifyVideoURL(strings.TrimPrefix(path, "/media/"), parsedPlayback.Query()) {
		t.Fatal("valid playback URL was rejected or unexpectedly contains an upload owner")
	}

	tampered := url.Values{}
	for key, values := range parsedPlayback.Query() {
		tampered[key] = append([]string(nil), values...)
	}
	signature := tampered.Get("signature")
	if signature[0] == '0' {
		tampered.Set("signature", "1"+signature[1:])
	} else {
		tampered.Set("signature", "0"+signature[1:])
	}
	if store.VerifyVideoURL(strings.TrimPrefix(path, "/media/"), tampered) {
		t.Fatal("tampered playback signature was accepted")
	}
	if store.VerifyVideoURL(strings.TrimPrefix(path, "/media/"), nil) {
		t.Fatal("video URL without a signature was accepted")
	}

	expiredAt := time.Now().Add(-time.Second).Unix()
	expired := url.Values{
		"expires":   {strconv.FormatInt(expiredAt, 10)},
		"signature": {store.videoSignature("playback", strings.TrimPrefix(path, "/media/"), "", expiredAt)},
	}
	if store.VerifyVideoURL(strings.TrimPrefix(path, "/media/"), expired) {
		t.Fatal("expired playback URL was accepted")
	}
}

func TestNewStoreRequiresSigningSecret(t *testing.T) {
	if _, err := NewStore(t.TempDir(), 1<<20, 1<<20, []byte("too-short"), nil); err == nil {
		t.Fatal("NewStore accepted a short signing secret")
	}
}
