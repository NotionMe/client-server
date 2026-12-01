package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"media-pipeline/model"
)

func TestDecodeValidTask(t *testing.T) {
	want := model.New("keynote.mp4", model.Res1080p)
	body, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	got, err := Decode(body)
	if err != nil {
		t.Fatalf("Decode() error = %v, want nil", err)
	}
	if got.ID != want.ID || got.Filename != want.Filename || got.Resolution != want.Resolution {
		t.Fatalf("Decode() = %+v, want %+v", got, want)
	}
}

func TestDecodeRejectsBadPayloads(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"truncated json", `{"id": "bad-task-payload", "filename":`},
		{"not json", `not-a-json-payload`},
		{"missing id", `{"filename":"a.mp4","resolution":"720p"}`},
		{"missing filename", `{"id":"1","resolution":"720p"}`},
		{"unsupported resolution", `{"id":"1","filename":"a.mp4","resolution":"8k"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Decode([]byte(tc.body)); err == nil {
				t.Fatalf("Decode(%q) = nil error, want error", tc.body)
			}
		})
	}
}

func TestProcessCompletes(t *testing.T) {
	if err := Process(context.Background(), 10*time.Millisecond); err != nil {
		t.Fatalf("Process() = %v, want nil", err)
	}
}

func TestProcessCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	err := Process(ctx, time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Process() = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("Process() waited %v after cancellation", elapsed)
	}
}
