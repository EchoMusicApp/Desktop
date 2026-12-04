package cast

import (
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

const responseTimeout = 6 * time.Second

// Client owns one CastV2 connection.
type Client struct {
	mu             sync.Mutex
	conn           net.Conn
	device         Device
	transportID    string
	sessionID      string
	mediaSessionID int
	requestID      int
	pending        map[int]chan map[string]any
	done           chan struct{}
	closeOnce      sync.Once
	playing        bool
}

func (c *Client) nextID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requestID++
	return c.requestID
}

func (c *Client) dial(device Device) (net.Conn, error) {
	address := net.JoinHostPort(device.Host, strconv.Itoa(device.Port))
	attempts := []struct {
		address string
		tls     bool
	}{
		{address, true}, {address, false}, {net.JoinHostPort(device.Host, "8443"), true},
	}
	var last error
	for _, attempt := range attempts {
		var conn net.Conn
		var err error
		if attempt.tls {
			conn, err = tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", attempt.address, &tls.Config{InsecureSkipVerify: true})
		} else {
			conn, err = net.DialTimeout("tcp", attempt.address, 5*time.Second)
		}
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

// Connect performs the receiver and media application handshake.
func (c *Client) Connect(device Device) error {
	conn, err := c.dial(device)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.conn, c.device = conn, device
	c.pending = make(map[int]chan map[string]any)
	c.done = make(chan struct{})
	c.transportID, c.sessionID, c.mediaSessionID = "", "", 0
	c.mu.Unlock()
	go c.readLoop(conn)

	if err := c.sendRaw(SenderID, ReceiverID, ConnectionNamespace, connectPayload()); err != nil {
		c.Close()
		return err
	}
	status, err := c.request(ReceiverID, ReceiverNamespace, getStatus(c.nextID()))
	if err != nil {
		c.Close()
		return err
	}
	c.readApp(status)
	c.mu.Lock()
	transport := c.transportID
	c.mu.Unlock()
	if transport == "" {
		if _, err := c.request(ReceiverID, ReceiverNamespace, launch(c.nextID())); err != nil {
			c.Close()
			return err
		}
		for attempt := 0; attempt < 2 && transport == ""; attempt++ {
			for i := 0; i < 24; i++ {
				time.Sleep(500 * time.Millisecond)
				status, err := c.request(ReceiverID, ReceiverNamespace, getStatus(c.nextID()))
				if err != nil {
					continue
				}
				c.readApp(status)
				c.mu.Lock()
				transport = c.transportID
				c.mu.Unlock()
				if transport != "" {
					break
				}
			}
		}
		if transport == "" {
			c.Close()
			return errors.New("cast: media receiver did not start")
		}
	}
	if err := c.sendRaw(SenderID, transport, ConnectionNamespace, connectPayload()); err != nil {
		c.Close()
		return err
	}
	go c.heartbeat()
	return nil
}

func (c *Client) readApp(status map[string]any) {
	receiver, _ := status["status"].(map[string]any)
	applications, _ := receiver["applications"].([]any)
	for _, value := range applications {
		app, ok := value.(map[string]any)
		if !ok || app["appId"] != DefaultAppID {
			continue
		}
		transport, _ := app["transportId"].(string)
		if transport == "" {
			transport, _ = app["sessionId"].(string)
		}
		session, _ := app["sessionId"].(string)
		if session == "" {
			session = transport
		}
		c.mu.Lock()
		c.transportID, c.sessionID = transport, session
		c.mu.Unlock()
		return
	}
}

func (c *Client) heartbeat() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			_ = c.sendRaw(SenderID, ReceiverID, HeartbeatNamespace, ping())
		}
	}
}

func (c *Client) sendRaw(source, destination, namespace, payload string) error {
	frame := Frame(Encode(Message{
		Source: source, Destination: destination, Namespace: namespace, Payload: payload,
	}))
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("cast: not connected")
	}
	_, err := conn.Write(frame)
	return err
}

func (c *Client) request(destination, namespace, payload string) (map[string]any, error) {
	id := 0
	var sent map[string]any
	if err := json.Unmarshal([]byte(payload), &sent); err == nil {
		if value, ok := sent["requestId"].(float64); ok {
			id = int(value)
		}
	}
	waiter := make(chan map[string]any, 1)
	c.mu.Lock()
	c.pending[id] = waiter
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	if err := c.sendRaw(SenderID, destination, namespace, payload); err != nil {
		return nil, err
	}
	select {
	case result := <-waiter:
		return result, nil
	case <-time.After(responseTimeout):
		return map[string]any{}, nil
	}
}

func (c *Client) readLoop(conn net.Conn) {
	defer c.Close()
	var buffer []byte
	chunk := make([]byte, 8192)
	for {
		count, err := conn.Read(chunk)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				// A lost connection simply ends the session.
			}
			return
		}
		buffer = append(buffer, chunk[:count]...)
		for len(buffer) >= 4 {
			length := int(binary.BigEndian.Uint32(buffer[:4]))
			if length <= 0 || length > 1<<20 {
				return
			}
			if len(buffer) < 4+length {
				break
			}
			body := buffer[4 : 4+length]
			buffer = buffer[4+length:]
			message, err := Decode(body)
			if err != nil {
				continue
			}
			c.handle(message)
		}
	}
}

func (c *Client) handle(message Message) {
	value, err := message.JSON()
	if err != nil {
		return
	}
	switch value["type"] {
	case "PING":
		_ = c.sendRaw(message.Destination, message.Source, HeartbeatNamespace, pong())
	case "RECEIVER_STATUS":
		c.readApp(value)
	case "MEDIA_STATUS":
		statuses, _ := value["status"].([]any)
		for _, item := range statuses {
			status, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if id, ok := status["mediaSessionId"].(float64); ok {
				c.mu.Lock()
				c.mediaSessionID = int(id)
				c.playing = status["playerState"] == "PLAYING"
				c.mu.Unlock()
			}
		}
	}
	if id, ok := value["requestId"].(float64); ok {
		c.mu.Lock()
		waiter := c.pending[int(id)]
		c.mu.Unlock()
		if waiter != nil {
			waiter <- value
		}
		return
	}
	c.mu.Lock()
	var first chan map[string]any
	for _, waiter := range c.pending {
		first = waiter
		break
	}
	c.mu.Unlock()
	if first != nil {
		first <- value
	}
}

// Load starts playing a media URL on the receiver.
func (c *Client) Load(contentID, contentType, title, artist, imageURL string, duration time.Duration) error {
	c.mu.Lock()
	transport, session := c.transportID, c.sessionID
	c.mu.Unlock()
	if transport == "" {
		return errors.New("cast: not connected to a media receiver")
	}
	id := c.nextID()
	if _, err := c.request(transport, MediaNamespace, LoadPayload(id, session, contentID, contentType, title, artist, imageURL, duration.Seconds())); err != nil {
		return err
	}
	for i := 0; i < 5; i++ {
		c.mu.Lock()
		mediaSession := c.mediaSessionID
		c.mu.Unlock()
		if mediaSession != 0 {
			c.mu.Lock()
			c.playing = true
			c.mu.Unlock()
			return nil
		}
		if _, err := c.request(transport, MediaNamespace, getStatus(c.nextID())); err != nil {
			return err
		}
		time.Sleep(400 * time.Millisecond)
	}
	return errors.New("cast: receiver did not report a media session")
}

// Play, Pause and Stop send media playback commands.
func (c *Client) Play() error  { return c.command("PLAY", 0) }
func (c *Client) Pause() error { return c.command("PAUSE", 0) }
func (c *Client) Stop() error  { return c.command("STOP", 0) }

func (c *Client) Seek(position time.Duration) error { return c.command("SEEK", position.Seconds()) }

func (c *Client) command(kind string, position float64) error {
	c.mu.Lock()
	transport, mediaSession := c.transportID, c.mediaSessionID
	c.mu.Unlock()
	if transport == "" {
		return errors.New("cast: not connected")
	}
	if mediaSession == 0 {
		if kind == "SEEK" {
			return errors.New("cast: no media session to seek")
		}
		return fmt.Errorf("cast: no media session for %s", kind)
	}
	_, err := c.request(transport, MediaNamespace, PlaybackPayload(c.nextID(), kind, mediaSession, position))
	return err
}

// SetVolume changes the receiver volume.
func (c *Client) SetVolume(level float64, muted bool) error {
	if level < 0 {
		level = 0
	}
	if level > 1 {
		level = 1
	}
	_, err := c.request(ReceiverID, ReceiverNamespace, VolumePayload(c.nextID(), level, muted))
	return err
}

// Playing reports the last MEDIA_STATUS playback state.
func (c *Client) Playing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.playing
}

// Device returns the connected receiver.
func (c *Client) Device() Device {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.device
}

// Close ends the session and stops the heartbeat.
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		close(c.done)
		if c.conn != nil {
			_ = c.conn.Close()
		}
		c.mu.Unlock()
	})
}
