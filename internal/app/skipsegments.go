package app

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/EchoMusicApp/Echo-Music/internal/sponsorblock"
)

const segmentsTimeout = 10 * time.Second

type segmentSkips struct {
	videoID string
	found   []sponsorblock.Segment
	left    []sponsorblock.Segment
	load    task
}

func (a *app) loadSegments() {
	s := &a.skips
	id := a.current.VideoID
	if !a.settings.SkipSegments || id == "" {
		s.load.stop()
		s.videoID, s.found, s.left = "", nil, nil
		return
	}
	if s.videoID == id {
		s.left = slices.Clone(s.found)
		return
	}
	s.videoID, s.found, s.left = id, nil, nil
	startTask(a, &s.load, segmentsTimeout, func(ctx context.Context) ([]sponsorblock.Segment, error) {
		return a.findSegments(ctx, id)
	}, func(found []sponsorblock.Segment, err error) {
		if err != nil {
			log.Printf("sponsorblock: video_id=%s: %v", id, err)
			s.videoID = ""
			return
		}
		s.found, s.left = found, slices.Clone(found)
	})
}

// skipSegment jumps over each part once per play, so seeking back into one plays it.
func (a *app) skipSegment() bool {
	s := &a.skips
	if len(s.left) == 0 || a.scrubbing || a.starting() || a.seeking.busy() {
		return false
	}
	at := a.player.Position()
	i := slices.IndexFunc(s.left, func(part sponsorblock.Segment) bool {
		everything := a.total > 0 && part.End-part.Start > a.total*9/10
		return part.Start <= at && at < part.End-time.Second/2 && part.Fits(a.total) && !everything
	})
	if i < 0 {
		return false
	}
	part := s.left[i]
	s.left = slices.Delete(s.left, i, i+1)
	a.notice = "Skipped " + part.What
	if a.total > 0 && part.End >= a.total-time.Second {
		a.trackEnded()
		return true
	}
	a.seekLocal(part.End)
	return true
}
