package dc

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// The two devices find each other by swapping one short code each: an
// invite from the first device and a reply from the second. A browser
// describes a link as a long text block (SDP). For a link that only
// carries data, almost all of it is fixed, so a code only keeps the parts
// that change: the login pair for the link (ufrag and pwd), the
// fingerprint of its encryption key, its role, and the addresses where
// the device can be reached. Unpack rebuilds a full description from them.
//
// Code layout (then base64url):
//   byte 0      'o' invite or 'a' reply
//   byte 1      setup role: 0 actpass, 1 active, 2 passive
//   ufrag, pwd  one length byte each, then the text
//   32 bytes    sha-256 fingerprint
//   then per address: kind byte, address bytes, 2 byte port
//     kind low bits: 1 IPv4 (4 bytes), 2 IPv6 (16), 3 name.local (16 byte id)
//     kind bit 4:    set for an address seen from the internet (srflx)

// CodePrefix marks a compact code. Codes made by the browser's own
// compression start with another prefix.
const CodePrefix = "1"

var setups = []string{"actpass", "active", "passive"}

// Pack turns an SDP description into a compact code. It fails when the
// description uses something the compact form cannot hold; callers then
// fall back to compressing the full text.
func Pack(kind, sdp string) (string, error) {
	var ufrag, pwd, setup string
	var fp []byte
	var cands [][]byte
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "a=ice-ufrag:"):
			ufrag = line[len("a=ice-ufrag:"):]
		case strings.HasPrefix(line, "a=ice-pwd:"):
			pwd = line[len("a=ice-pwd:"):]
		case strings.HasPrefix(line, "a=setup:"):
			setup = line[len("a=setup:"):]
		case strings.HasPrefix(line, "a=fingerprint:"):
			f := strings.Fields(line[len("a=fingerprint:"):])
			if len(f) != 2 || !strings.EqualFold(f[0], "sha-256") {
				return "", errors.New("unsupported fingerprint")
			}
			b, err := hex.DecodeString(strings.ReplaceAll(f[1], ":", ""))
			if err != nil || len(b) != 32 {
				return "", errors.New("bad fingerprint")
			}
			fp = b
		case strings.HasPrefix(line, "a=candidate:"):
			if c, ok := packCandidate(line[len("a=candidate:"):]); ok {
				cands = append(cands, c)
			}
		case strings.HasPrefix(line, "m=") && !strings.Contains(line, "webrtc-datachannel"):
			return "", errors.New("not a data-only description")
		}
	}
	role := -1
	for i, s := range setups {
		if s == setup {
			role = i
		}
	}
	if kind != "offer" && kind != "answer" {
		return "", errors.New("unknown kind")
	}
	if ufrag == "" || pwd == "" || fp == nil || role < 0 || len(ufrag) > 255 || len(pwd) > 255 {
		return "", errors.New("description is missing a part")
	}
	out := []byte{kind[0], byte(role), byte(len(ufrag))}
	out = append(out, ufrag...)
	out = append(out, byte(len(pwd)))
	out = append(out, pwd...)
	out = append(out, fp...)
	for _, c := range cands {
		out = append(out, c...)
	}
	return CodePrefix + base64.RawURLEncoding.EncodeToString(out), nil
}

func packCandidate(c string) ([]byte, bool) {
	f := strings.Fields(c)
	// foundation component protocol priority address port typ type ...
	if len(f) < 8 || f[1] != "1" || !strings.EqualFold(f[2], "udp") || f[6] != "typ" {
		return nil, false
	}
	var kind byte
	switch f[7] {
	case "host":
	case "srflx":
		kind = 0x10
	default:
		return nil, false
	}
	port, err := strconv.Atoi(f[5])
	if err != nil || port <= 0 || port > 65535 {
		return nil, false
	}
	var addr []byte
	if ip, err := netip.ParseAddr(f[4]); err == nil {
		ip = ip.Unmap()
		if ip.Is4() {
			kind |= 1
		} else {
			kind |= 2
		}
		addr = ip.AsSlice()
	} else if id, ok := parseLocalName(f[4]); ok {
		kind |= 3
		addr = id
	} else {
		return nil, false
	}
	out := append([]byte{kind}, addr...)
	return binary.BigEndian.AppendUint16(out, uint16(port)), true
}

// parseLocalName reads a private name like
// 1f0b8c3a-7d1e-4b5a-9c2d-3e4f5a6b7c8d.local into its 16 bytes.
func parseLocalName(s string) ([]byte, bool) {
	if !strings.HasSuffix(s, ".local") {
		return nil, false
	}
	h := strings.ReplaceAll(strings.TrimSuffix(s, ".local"), "-", "")
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 16 {
		return nil, false
	}
	return b, true
}

func localName(b []byte) string {
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:] + ".local"
}

// Unpack rebuilds a full SDP description from a compact code.
func Unpack(code string) (kind, sdp string, err error) {
	if !strings.HasPrefix(code, CodePrefix) {
		return "", "", errors.New("not a compact code")
	}
	b, err := base64.RawURLEncoding.DecodeString(code[len(CodePrefix):])
	if err != nil {
		return "", "", errors.New("the code is damaged")
	}
	short := errors.New("the code is cut off")
	if len(b) < 3 {
		return "", "", short
	}
	switch b[0] {
	case 'o':
		kind = "offer"
	case 'a':
		kind = "answer"
	default:
		return "", "", errors.New("unknown code type")
	}
	if int(b[1]) >= len(setups) {
		return "", "", errors.New("unknown role")
	}
	setup := setups[b[1]]
	p := 2
	str := func() (string, bool) {
		if p >= len(b) || p+1+int(b[p]) > len(b) {
			return "", false
		}
		n := int(b[p])
		s := string(b[p+1 : p+1+n])
		p += 1 + n
		return s, true
	}
	ufrag, ok1 := str()
	pwd, ok2 := str()
	if !ok1 || !ok2 || p+32 > len(b) {
		return "", "", short
	}
	fpHex := strings.ToUpper(hex.EncodeToString(b[p : p+32]))
	p += 32
	var fp []string
	for i := 0; i < len(fpHex); i += 2 {
		fp = append(fp, fpHex[i:i+2])
	}

	var cands []string
	for n := 0; p < len(b); n++ {
		k := b[p]
		p++
		size := map[byte]int{1: 4, 2: 16, 3: 16}[k&0x0f]
		if size == 0 || p+size+2 > len(b) {
			return "", "", short
		}
		raw := b[p : p+size]
		p += size
		port := binary.BigEndian.Uint16(b[p:])
		p += 2
		var addr string
		switch k & 0x0f {
		case 3:
			addr = localName(raw)
		default:
			ip, _ := netip.AddrFromSlice(raw)
			addr = ip.String()
		}
		typ, pref := "host", 126
		if k&0x10 != 0 {
			typ, pref = "srflx", 100
		}
		prio := pref<<24 | (65535-n)<<8 | 255
		line := fmt.Sprintf("a=candidate:%d 1 udp %d %s %d typ %s", n+1, prio, addr, port, typ)
		if typ == "srflx" {
			line += " raddr 0.0.0.0 rport 0"
		}
		cands = append(cands, line)
	}

	lines := []string{
		"v=0",
		"o=- 1 2 IN IP4 127.0.0.1",
		"s=-",
		"t=0 0",
		"a=group:BUNDLE 0",
		"a=msid-semantic: WMS",
		"m=application 9 UDP/DTLS/SCTP webrtc-datachannel",
		"c=IN IP4 0.0.0.0",
	}
	lines = append(lines, cands...)
	lines = append(lines,
		"a=end-of-candidates",
		"a=ice-ufrag:"+ufrag,
		"a=ice-pwd:"+pwd,
		"a=fingerprint:sha-256 "+strings.Join(fp, ":"),
		"a=setup:"+setup,
		"a=mid:0",
		"a=sctp-port:5000",
		"a=max-message-size:262144",
	)
	return kind, strings.Join(lines, "\r\n") + "\r\n", nil
}
