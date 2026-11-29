package cast

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	mdnsAddress = "224.0.0.251:5353"
	mdnsService = "_googlecast._tcp.local"
	dialAddress = "239.255.255.250:1900"
	dialSearch  = "urn:dial-multiscreen-org:service:dial:1"
)

// Device is a discoverable Cast receiver.
type Device struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Model string `json:"model,omitempty"`
	Kind  string `json:"kind,omitempty"`
}

// ParseTXT turns a grouped mDNS TXT record into a key/value map.
func ParseTXT(text string) map[string]string {
	result := make(map[string]string)
	for _, part := range strings.Split(text, "#") {
		if key, value, ok := strings.Cut(part, "="); ok {
			result[key] = value
		}
	}
	return result
}

// KindFromName classifies a receiver from its friendly name and model.
func KindFromName(name, model string) string {
	value := strings.ToLower(name + " " + model)
	for _, word := range []string{"tv", "bravia", "webos", "tizen", "fire tv", "android tv", "google tv", "smart tv", "display", "shield", "monitor", "hisense", "tcl", "samsung", "lg", "sony", "vizio", "philips"} {
		if strings.Contains(value, word) {
			return "TV"
		}
	}
	for _, word := range []string{"home", "nest", "speaker", "audio", "soundbar", "max", "mini", "echo", "alexa", "sonos", "jbl", "bose"} {
		if strings.Contains(value, word) {
			return "Speaker"
		}
	}
	for _, word := range []string{"chromecast", "cast"} {
		if strings.Contains(value, word) {
			return "Chromecast"
		}
	}
	return "Cast device"
}

// Discover looks for receivers through mDNS and DIAL in parallel.
func Discover(ctx context.Context, timeout time.Duration) []Device {
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	var wg sync.WaitGroup
	results := make(chan Device, 32)
	for _, discover := range []func(context.Context, time.Duration, chan<- Device){discoverMDNS, discoverDIAL} {
		wg.Add(1)
		go func(fn func(context.Context, time.Duration, chan<- Device)) {
			defer wg.Done()
			fn(ctx, timeout, results)
		}(discover)
	}
	wg.Wait()
	close(results)
	seen := make(map[string]Device)
	for device := range results {
		if device.Host == "" {
			continue
		}
		if existing, ok := seen[device.Host]; !ok || len(device.Name) > len(existing.Name) {
			seen[device.Host] = device
		}
	}
	devices := make([]Device, 0, len(seen))
	for _, device := range seen {
		if device.Port <= 0 {
			device.Port = DefaultPort
		}
		if device.Kind == "" {
			device.Kind = KindFromName(device.Name, device.Model)
		}
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices
}

func queryPacket(name string) []byte {
	packet := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			continue
		}
		packet = append(packet, byte(len(label)))
		packet = append(packet, label...)
	}
	return append(packet, 0, 0, 0, 12, 0, 1) // PTR, IN
}

func readDNSName(data []byte, offset *int) (string, error) {
	var labels []string
	jumps := 0
	for {
		if *offset >= len(data) || jumps > 128 {
			return "", fmt.Errorf("cast: invalid DNS name")
		}
		length := int(data[*offset])
		*offset++
		if length == 0 {
			break
		}
		if length&0xc0 == 0xc0 {
			if *offset >= len(data) {
				return "", fmt.Errorf("cast: invalid DNS pointer")
			}
			target := (length&0x3f)<<8 | int(data[*offset])
			*offset++
			saved := *offset
			*offset = target
			label, err := readDNSName(data, offset)
			if err != nil {
				return "", err
			}
			labels = append(labels, label)
			*offset = saved
			jumps++
			break
		}
		if *offset+length > len(data) {
			return "", fmt.Errorf("cast: truncated DNS name")
		}
		labels = append(labels, string(data[*offset:*offset+length]))
		*offset += length
	}
	return strings.Join(labels, "."), nil
}

func parsePTRResponse(data []byte, devices chan<- Device) {
	if len(data) < 12 {
		return
	}
	sections := []int{int(binary.BigEndian.Uint16(data[4:6])), int(binary.BigEndian.Uint16(data[6:8])), int(binary.BigEndian.Uint16(data[8:10])), int(binary.BigEndian.Uint16(data[10:12]))}
	offset := 12
	instances := make(map[string]bool)
	targets := make(map[string]int)
	addresses := make(map[string]string)
	txt := make(map[string]string)
	for section, count := range sections {
		for i := 0; i < count; i++ {
			owner, err := readDNSName(data, &offset)
			if err != nil || offset+4 > len(data) {
				return
			}
			recordType := int(binary.BigEndian.Uint16(data[offset : offset+2]))
			offset += 4
			length := int(binary.BigEndian.Uint16(data[offset : offset+2]))
			offset += 2
			end := offset + length
			if end > len(data) {
				return
			}
			if section > 0 {
				switch recordType {
				case 12: // PTR
					name, err := readDNSName(data, &offset)
					if err == nil && strings.Contains(strings.ToLower(name), "googlecast") {
						instances[name] = true
					}
				case 33: // SRV
					if offset+6 <= end {
						port := int(binary.BigEndian.Uint16(data[offset+4 : offset+6]))
						target, err := readDNSName(data, &[]int{offset + 6}[0])
						if err == nil {
							targets[target] = port
						}
					}
				case 1: // A
					if offset+4 <= end {
						addresses[strings.TrimSuffix(owner, ".")] = net.IPv4(data[offset], data[offset+1], data[offset+2], data[offset+3]).String()
					}
				case 16: // TXT
					parts := make([]string, 0, 4)
					for cursor := offset; cursor < end; {
						size := int(data[cursor])
						cursor++
						if size == 0 || cursor+size > end {
							break
						}
						parts = append(parts, string(data[cursor:cursor+size]))
						cursor += size
					}
					for key, value := range ParseTXT(strings.Join(parts, "#")) {
						txt[key] = value
					}
				}
			}
			offset = end
		}
	}
	for instance := range instances {
		host := addresses[instance]
		if host == "" {
			host = addresses[strings.TrimSuffix(instance, ".")]
		}
		for target := range targets {
			if host == "" {
				host = addresses[target]
			}
			if host == "" && net.ParseIP(target) != nil {
				host = target
			}
		}
		if host == "" {
			continue
		}
		port := DefaultPort
		for target, value := range targets {
			if value > 0 && (target == instance || addresses[target] == host || net.ParseIP(target) != nil) {
				port = value
			}
		}
		devices <- Device{ID: instance, Name: txt["fn"], Host: host, Port: port, Model: txt["md"]}
	}
}

func readNameAt(data []byte, offset int) string {
	pos := offset
	name, err := readDNSName(data, &pos)
	if err != nil {
		return ""
	}
	return name
}

func discoverMDNS(ctx context.Context, timeout time.Duration, devices chan<- Device) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return
	}
	defer conn.Close()
	address, err := net.ResolveUDPAddr("udp4", mdnsAddress)
	if err != nil {
		return
	}
	if _, err := conn.WriteTo(queryPacket(mdnsService), address); err != nil {
		return
	}
	buffer := make([]byte, 8192)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
			return
		}
		count, _, err := conn.ReadFrom(buffer)
		if err != nil || count == 0 {
			continue
		}
		parsePTRResponse(buffer[:count], devices)
	}
}

var locationPattern = regexp.MustCompile(`(?i)location:\s*([^\r\n]+)`)
var friendlyPattern = regexp.MustCompile(`(?i)<friendlyName>(.*?)</friendlyName>`)
var modelPattern = regexp.MustCompile(`(?i)<modelName>(.*?)</modelName>`)

func discoverDIAL(ctx context.Context, timeout time.Duration, devices chan<- Device) {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return
	}
	defer conn.Close()
	address, err := net.ResolveUDPAddr("udp4", dialAddress)
	if err != nil {
		return
	}
	request := fmt.Sprintf("M-SEARCH * HTTP/1.1\r\nHOST: %s\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: %s\r\n\r\n", dialAddress, dialSearch)
	for i := 0; i < 2; i++ {
		if _, err := conn.WriteTo([]byte(request), address); err != nil {
			return
		}
		if i == 0 {
			time.Sleep(400 * time.Millisecond)
		}
	}
	seen := make(map[string]bool)
	buffer := make([]byte, 8192)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
			return
		}
		count, _, err := conn.ReadFrom(buffer)
		if err != nil || count == 0 {
			continue
		}
		response := string(buffer[:count])
		if !strings.Contains(strings.ToLower(response), strings.ToLower(dialSearch)) {
			continue
		}
		match := locationPattern.FindStringSubmatch(response)
		if len(match) < 2 {
			continue
		}
		location := strings.TrimSpace(match[1])
		host := dialHost(location)
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		device := Device{ID: host, Name: host, Host: host, Port: DefaultPort}
		if client := (&http.Client{Timeout: 2 * time.Second}); client != nil {
			if resp, err := client.Get(location); err == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
				resp.Body.Close()
				if name := friendlyPattern.FindSubmatch(body); len(name) > 1 {
					device.Name = string(name[1])
				}
				if model := modelPattern.FindSubmatch(body); len(model) > 1 {
					device.Model = string(model[1])
				}
			}
		}
		if conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, "8009"), time.Second); err == nil {
			conn.Close()
			devices <- device
		}
	}
}

func dialHost(location string) string {
	parsed, err := url.Parse(location)
	if err != nil {
		return ""
	}
	host := parsed.Hostname()
	if parsed.Port() == "8009" || parsed.Port() == "8008" || host == "" {
		return host
	}
	return host
}
