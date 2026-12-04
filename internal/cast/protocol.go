// Package cast implements the CastV2 protocol used to hand a song off to a
// Chromecast or Cast-capable TV without the Google Play Services SDK.
package cast

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	ConnectionNamespace = "urn:x-cast:com.google.cast.tp.connection"
	HeartbeatNamespace  = "urn:x-cast:com.google.cast.tp.heartbeat"
	ReceiverNamespace   = "urn:x-cast:com.google.cast.receiver"
	MediaNamespace      = "urn:x-cast:com.google.cast.media"
	SenderID            = "sender-0"
	ReceiverID          = "receiver-0"
	DefaultAppID        = "CC1AD845"
	DefaultPort         = 8009
)

// Message is one CastV2 protobuf message.
type Message struct {
	Source, Destination, Namespace string
	Payload                        string
}

func appendVarint(buffer []byte, value uint64) []byte {
	for value >= 0x80 {
		buffer = append(buffer, byte(value)|0x80)
		value >>= 7
	}
	return append(buffer, byte(value))
}

func appendFieldString(buffer []byte, field int, value string) []byte {
	buffer = appendVarint(buffer, uint64(field<<3|2))
	buffer = appendVarint(buffer, uint64(len(value)))
	return append(buffer, value...)
}

// Encode serialises a CastMessage proto2 body.
func Encode(message Message) []byte {
	buffer := appendVarint(nil, 1<<3|0) // protocol_version = CASTV2_1_0
	buffer = appendVarint(buffer, 0)
	buffer = appendFieldString(buffer, 2, message.Source)
	buffer = appendFieldString(buffer, 3, message.Destination)
	buffer = appendFieldString(buffer, 4, message.Namespace)
	buffer = appendVarint(buffer, 5<<3|0) // payload_type = STRING
	buffer = appendVarint(buffer, 0)
	return appendFieldString(buffer, 6, message.Payload)
}

// Frame prefixes a protobuf body with its four-byte big-endian length.
func Frame(body []byte) []byte {
	frame := make([]byte, 4+len(body))
	binary.BigEndian.PutUint32(frame, uint32(len(body)))
	copy(frame[4:], body)
	return frame
}

func readVarint(data []byte, offset *int) (uint64, error) {
	var value uint64
	for shift := 0; ; shift += 7 {
		if *offset >= len(data) || shift > 63 {
			return 0, errors.New("cast: invalid varint")
		}
		byteValue := data[*offset]
		*offset++
		value |= uint64(byteValue&0x7f) << shift
		if byteValue&0x80 == 0 {
			return value, nil
		}
	}
}

// Decode parses a CastMessage proto2 body.
func Decode(body []byte) (Message, error) {
	var message Message
	for offset := 0; offset < len(body); {
		tag, err := readVarint(body, &offset)
		if err != nil {
			return Message{}, err
		}
		field, wire := int(tag>>3), int(tag&7)
		switch wire {
		case 0:
			if _, err := readVarint(body, &offset); err != nil {
				return Message{}, err
			}
		case 2:
			length, err := readVarint(body, &offset)
			if err != nil || length > uint64(len(body)-offset) {
				return Message{}, errors.New("cast: invalid field length")
			}
			value := string(body[offset : offset+int(length)])
			offset += int(length)
			switch field {
			case 2:
				message.Source = value
			case 3:
				message.Destination = value
			case 4:
				message.Namespace = value
			case 6:
				message.Payload = value
			}
		default:
			return Message{}, fmt.Errorf("cast: unsupported wire type %d", wire)
		}
	}
	return message, nil
}

// JSON decodes the string payload into a map.
func (m Message) JSON() (map[string]any, error) {
	var value map[string]any
	if err := json.Unmarshal([]byte(m.Payload), &value); err != nil {
		return nil, err
	}
	return value, nil
}

func payload(requestID int, values map[string]any) string {
	values["requestId"] = requestID
	data, _ := json.Marshal(values)
	return string(data)
}

func connectPayload() string {
	data, _ := json.Marshal(map[string]any{
		"type": "CONNECT", "origin": map[string]any{}, "userAgent": "EchoMusicDesktop",
		"senderInfo": map[string]any{
			"sdkType": 2, "version": "15.605.1.3", "browserVersion": "44.0.2403.30",
			"platform": 4, "systemVersion": "Echo Music Desktop", "connectionType": 1,
		},
	})
	return string(data)
}

func getStatus(requestID int) string { return payload(requestID, map[string]any{"type": "GET_STATUS"}) }

func launch(requestID int) string {
	return payload(requestID, map[string]any{"type": "LAUNCH", "appId": DefaultAppID})
}

func ping() string {
	data, _ := json.Marshal(map[string]any{"type": "PING"})
	return string(data)
}

func pong() string {
	data, _ := json.Marshal(map[string]any{"type": "PONG"})
	return string(data)
}

// LoadPayload builds a MEDIA LOAD command.
func LoadPayload(requestID int, sessionID, contentID, contentType, title, artist, imageURL string, durationSeconds float64) string {
	return payload(requestID, map[string]any{
		"type": "LOAD", "sessionId": sessionID, "autoplay": true, "currentTime": 0,
		"media": map[string]any{
			"contentId": contentID, "contentType": contentType, "streamType": "BUFFERED",
			"metadata": map[string]any{
				"metadataType": 3, "title": title, "subtitle": artist,
				"images": []any{map[string]any{"url": imageURL}}, "duration": durationSeconds,
			},
		},
	})
}

// PlaybackPayload builds PLAY, PAUSE, STOP or SEEK.
func PlaybackPayload(requestID int, command string, mediaSessionID int, positionSeconds float64) string {
	values := map[string]any{"type": command, "mediaSessionId": mediaSessionID}
	if command == "SEEK" {
		values["seekOptions"] = map[string]any{"position": positionSeconds}
	}
	return payload(requestID, values)
}

// VolumePayload builds SET_VOLUME for the receiver.
func VolumePayload(requestID int, level float64, muted bool) string {
	return payload(requestID, map[string]any{
		"type": "SET_VOLUME", "volume": map[string]any{"level": level, "muted": muted},
	})
}
