package main

import (
	"context"
	"errors"
	"testing"

	"quasarbridge/internal/bridge"
	"quasarbridge/internal/dialogue"
	"quasarbridge/internal/sound"
)

type queryResolverFunc func(context.Context, string) (bridge.Resolution, error)

func (f queryResolverFunc) Resolve(ctx context.Context, text string) (bridge.Resolution, error) {
	return f(ctx, text)
}

// A failed or canceled resolution must discard even previously captured playback.
func TestResolveQueryDiscardsFailedPlayback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{
		{name: "resolver failed"},
		{name: "canceled after capture", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := errors.New("resolution failed")
			if tc.cancel {
				want = context.Canceled
			}
			report, err := resolveQuery(ctx, queryResolverFunc(func(ctx context.Context, text string) (bridge.Resolution, error) {
				if text != "play a signal" || !sound.HasPlayer(ctx) || dialogue.SpeakerKey(ctx) == "" {
					t.Fatal("query has no diagnostic speaker/player context")
				}
				if err := sound.Play(ctx, sound.Request{URL: "https://audio.example/live.m3u8?token=private"}); err != nil {
					t.Fatal(err)
				}
				resolution := bridge.Resolution{Route: "llm", Answer: "queued"}
				if tc.cancel {
					cancel()
					return resolution, nil
				}
				return resolution, want
			}), "play a signal", nil)
			if !errors.Is(err, want) || report.Route != "llm" || report.Answer != "" || len(report.Playback) != 0 || report.PlaybackSimulated {
				t.Fatalf("failed playback reported as success: report=%+v error=%v want=%v", report, err, want)
			}
		})
	}
}

func TestResolveQueryRejectsCanceledPlayback(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	report, err := resolveQuery(ctx, queryResolverFunc(func(ctx context.Context, _ string) (bridge.Resolution, error) {
		return bridge.Resolution{Route: "music"}, sound.Play(ctx, sound.Request{URL: "https://audio.example/live.m3u8"})
	}), "play a stream", nil)
	if !errors.Is(err, context.Canceled) || len(report.Playback) != 0 || report.PlaybackSimulated {
		t.Fatalf("canceled playback reported as success: report=%+v error=%v", report, err)
	}
}
