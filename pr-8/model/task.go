package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Resolution string

const (
	Res480p  Resolution = "480p"
	Res720p  Resolution = "720p"
	Res1080p Resolution = "1080p"
	Res1440p Resolution = "1440p"
	Res4K    Resolution = "2160p"
)

var SupportedResolutions = []Resolution{Res480p, Res720p, Res1080p, Res1440p, Res4K}

type VideoTask struct {
	ID         string     `json:"id"`
	Filename   string     `json:"filename"`
	Resolution Resolution `json:"resolution"`
	CreatedAt  time.Time  `json:"created_at"`
}

func New(filename string, res Resolution) VideoTask {
	return VideoTask{
		ID:         uuid.NewString(),
		Filename:   filename,
		Resolution: res,
		CreatedAt:  time.Now().UTC(),
	}
}

var (
	ErrEmptyID       = errors.New("task id is required")
	ErrEmptyFilename = errors.New("filename is required")
)

func (t VideoTask) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return ErrEmptyID
	}
	if strings.TrimSpace(t.Filename) == "" {
		return ErrEmptyFilename
	}
	if !IsSupportedResolution(t.Resolution) {
		return fmt.Errorf("unsupported resolution %q, allowed: %s",
			t.Resolution, strings.Join(SupportedNames(), ", "))
	}
	return nil
}

func IsSupportedResolution(res Resolution) bool {
	for _, r := range SupportedResolutions {
		if r == res {
			return true
		}
	}
	return false
}

func SupportedNames() []string {
	names := make([]string, len(SupportedResolutions))
	for i, r := range SupportedResolutions {
		names[i] = string(r)
	}
	return names
}
