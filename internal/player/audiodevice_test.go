package player

import (
	"testing"
	"time"

	"github.com/ebitengine/oto/v3"
)

func TestOtoContextOptionsSetADeviceBuffer(t *testing.T) {
	options := otoContextOptions()

	if options.BufferSize != deviceBufferSize {
		t.Fatalf("BufferSize = %v, want %v", options.BufferSize, deviceBufferSize)
	}
	if options.BufferSize < 100*time.Millisecond {
		t.Fatalf("BufferSize = %v, too short to ride out a scheduling stall", options.BufferSize)
	}
	if options.SampleRate != sampleRate || options.ChannelCount != channelCount {
		t.Fatalf(
			"format = %d Hz / %d ch, want %d Hz / %d ch",
			options.SampleRate, options.ChannelCount, sampleRate, channelCount,
		)
	}
	if options.Format != oto.FormatSignedInt16LE {
		t.Fatalf("Format = %v, want signed 16-bit little endian", options.Format)
	}
	if options.ApplicationName != "Echo Music" {
		t.Fatalf("ApplicationName = %q, want %q", options.ApplicationName, "Echo Music")
	}
}
