package model

import (
	"errors"
	"testing"
)

func TestNewProducesValidTask(t *testing.T) {
	first := New("keynote.mp4", Res1080p)
	second := New("keynote.mp4", Res1080p)

	if err := first.Validate(); err != nil {
		t.Fatalf("New() produced invalid task: %v", err)
	}
	if first.ID == "" {
		t.Fatal("New() must generate an ID")
	}
	if first.ID == second.ID {
		t.Fatalf("IDs must be unique, got %q twice", first.ID)
	}
	if first.CreatedAt.IsZero() {
		t.Fatal("CreatedAt must be set")
	}
}

func TestValidate(t *testing.T) {
	valid := VideoTask{ID: "id-1", Filename: "clip.mp4", Resolution: Res720p}

	tests := []struct {
		name    string
		mutate  func(*VideoTask)
		wantErr error
		anyErr  bool
	}{
		{"valid task", func(*VideoTask) {}, nil, false},
		{"empty id", func(t *VideoTask) { t.ID = "  " }, ErrEmptyID, false},
		{"empty filename", func(t *VideoTask) { t.Filename = "" }, ErrEmptyFilename, false},
		{"unsupported resolution", func(t *VideoTask) { t.Resolution = "8k" }, nil, true},
		{"empty resolution", func(t *VideoTask) { t.Resolution = "" }, nil, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			task := valid
			tc.mutate(&task)

			err := task.Validate()
			switch {
			case tc.wantErr != nil:
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Validate() = %v, want %v", err, tc.wantErr)
				}
			case tc.anyErr:
				if err == nil {
					t.Fatal("Validate() = nil, want an error")
				}
			case err != nil:
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestIsSupportedResolution(t *testing.T) {
	for _, res := range SupportedResolutions {
		if !IsSupportedResolution(res) {
			t.Errorf("IsSupportedResolution(%q) = false, want true", res)
		}
	}
	if IsSupportedResolution("8k") {
		t.Error(`IsSupportedResolution("8k") = true, want false`)
	}
}
