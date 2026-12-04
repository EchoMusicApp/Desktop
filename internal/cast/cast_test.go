package cast

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	original := Message{
		Source: SenderID, Destination: ReceiverID, Namespace: MediaNamespace,
		Payload: LoadPayload(7, "session", "http://lan/audio", "audio/mpeg", "Song", "Artist", "", 210.0),
	}
	decoded, err := Decode(Encode(original))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Source != original.Source || decoded.Destination != original.Destination ||
		decoded.Namespace != original.Namespace || decoded.Payload != original.Payload {
		t.Fatalf("decoded = %+v", decoded)
	}
	value, err := decoded.JSON()
	if err != nil || value["type"] != "LOAD" || value["requestId"].(float64) != 7 {
		t.Fatalf("payload = %+v, err = %v", value, err)
	}
	media := value["media"].(map[string]any)
	if media["contentType"] != "audio/mpeg" {
		t.Fatalf("media = %+v", media)
	}
}

func TestFrameLength(t *testing.T) {
	frame := Frame(Encode(Message{Source: "a", Destination: "b", Namespace: "c", Payload: "d"}))
	if len(frame) < 4 || int(binary.BigEndian.Uint32(frame[:4])) != len(frame)-4 {
		t.Fatalf("frame length = %d, body = %d", len(frame), len(frame)-4)
	}
}

func TestPayloads(t *testing.T) {
	if !strings.Contains(connectPayload(), DefaultAppID) && !strings.Contains(launch(1), DefaultAppID) {
		t.Fatal("launch does not use the default media receiver")
	}
	if !strings.Contains(VolumePayload(2, 0.5, false), "SET_VOLUME") {
		t.Fatal("volume payload is wrong")
	}
	if !strings.Contains(PlaybackPayload(3, "SEEK", 4, 12.5), "seekOptions") {
		t.Fatal("seek payload is wrong")
	}
}

func TestParseTXTAndKind(t *testing.T) {
	values := ParseTXT("fn=Living Room#md=Chromecast#id=abc")
	if values["fn"] != "Living Room" || values["md"] != "Chromecast" {
		t.Fatalf("txt = %+v", values)
	}
	if KindFromName("Sony Bravia", "") != "TV" {
		t.Fatal("TV classification failed")
	}
	if KindFromName("Nest Mini", "") != "Speaker" {
		t.Fatal("speaker classification failed")
	}
}

func TestQueryPacket(t *testing.T) {
	packet := queryPacket(mdnsService)
	if string(packet[12:]) == "" || packet[len(packet)-1] != 1 {
		t.Fatalf("query packet = %v", packet)
	}
}
