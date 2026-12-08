package dc

import (
	"strings"
	"testing"
)

const sampleOffer = "v=0\r\no=- 8539595397768413498 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\na=group:BUNDLE 0\r\na=extmap-allow-mixed\r\na=msid-semantic: WMS\r\n" +
	"m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 0.0.0.0\r\n" +
	"a=candidate:3320 1 udp 2122260223 1f0b8c3a-7d1e-4b5a-9c2d-3e4f5a6b7c8d.local 54400 typ host generation 0 network-cost 999\r\n" +
	"a=candidate:1100 1 tcp 1518280447 1f0b8c3a-7d1e-4b5a-9c2d-3e4f5a6b7c8d.local 9 typ host tcptype active generation 0\r\n" +
	"a=candidate:842 1 udp 1686052607 203.0.113.7 61234 typ srflx raddr 0.0.0.0 rport 0 generation 0 network-cost 999\r\n" +
	"a=candidate:77 1 udp 1686052607 2001:db8::1 40000 typ srflx raddr :: rport 0 generation 0\r\n" +
	"a=candidate:78 1 udp 41885439 198.51.100.2 3478 typ relay raddr 203.0.113.7 rport 61234\r\n" +
	"a=ice-ufrag:nhWK\r\na=ice-pwd:3xz6q+ZnxSn3Yg2y2tjJSRjI\r\na=ice-options:trickle\r\n" +
	"a=fingerprint:sha-256 D0:E2:EC:D0:D8:4E:E6:9C:53:C0:27:FB:D8:0C:EE:F2:30:4A:F2:BC:E5:07:88:66:F5:77:5C:A8:4D:D8:9A:50\r\n" +
	"a=setup:actpass\r\na=mid:0\r\na=sctp-port:5000\r\na=max-message-size:262144\r\n"

func TestPackUnpackKeepsWhatMatters(t *testing.T) {
	code, err := Pack("offer", sampleOffer)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) > 160 {
		t.Errorf("code is %d characters, want it short", len(code))
	}
	kind, sdp, err := Unpack(code)
	if err != nil || kind != "offer" {
		t.Fatalf("unpack: %v %q", err, kind)
	}
	for _, want := range []string{
		"a=ice-ufrag:nhWK\r\n",
		"a=ice-pwd:3xz6q+ZnxSn3Yg2y2tjJSRjI\r\n",
		"a=fingerprint:sha-256 D0:E2:EC:D0:D8:4E:E6:9C:53:C0:27:FB:D8:0C:EE:F2:30:4A:F2:BC:E5:07:88:66:F5:77:5C:A8:4D:D8:9A:50\r\n",
		"a=setup:actpass\r\n",
		" 1f0b8c3a-7d1e-4b5a-9c2d-3e4f5a6b7c8d.local 54400 typ host",
		" 203.0.113.7 61234 typ srflx",
		" 2001:db8::1 40000 typ srflx",
		"m=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\n",
		"a=sctp-port:5000\r\n",
	} {
		if !strings.Contains(sdp, want) {
			t.Errorf("rebuilt description is missing %q\n%s", want, sdp)
		}
	}
	if strings.Contains(sdp, " tcp ") || strings.Contains(sdp, "relay") {
		t.Error("tcp or relay addresses should be dropped")
	}
	if strings.Count(sdp, "a=candidate:") != 3 {
		t.Errorf("want 3 addresses:\n%s", sdp)
	}
	// host must outrank srflx so devices on one network try the short path first
	if strings.Index(sdp, "typ host") > strings.Index(sdp, "typ srflx") {
		t.Error("address order changed")
	}
}

func TestReplyRole(t *testing.T) {
	answer := strings.Replace(sampleOffer, "a=setup:actpass", "a=setup:active", 1)
	code, err := Pack("answer", answer)
	if err != nil {
		t.Fatal(err)
	}
	kind, sdp, err := Unpack(code)
	if err != nil || kind != "answer" || !strings.Contains(sdp, "a=setup:active\r\n") {
		t.Fatalf("%v %q\n%s", err, kind, sdp)
	}
}

func TestPackRefusesWhatItCannotHold(t *testing.T) {
	if _, err := Pack("offer", strings.Replace(sampleOffer, "sha-256", "sha-1", 1)); err == nil {
		t.Error("sha-1 fingerprint should fall back")
	}
	if _, err := Pack("offer", sampleOffer+"m=audio 9 UDP/TLS/RTP/SAVPF 111\r\n"); err == nil {
		t.Error("audio should fall back")
	}
	if _, err := Pack("offer", strings.Replace(sampleOffer, "a=ice-pwd:", "a=x-pwd:", 1)); err == nil {
		t.Error("missing pwd should fail")
	}
}

func TestUnpackRejectsDamage(t *testing.T) {
	code, _ := Pack("offer", sampleOffer)
	for _, bad := range []string{"", "0abc", "1", code[:20], code[:len(code)-3], "1!!!!"} {
		if _, _, err := Unpack(bad); err == nil {
			t.Errorf("Unpack(%q) should fail", bad)
		}
	}
}
