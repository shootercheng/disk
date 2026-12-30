package tests

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shootercheng/disk/v3/internal/server"
	"github.com/shootercheng/disk/v3/internal/store"
	"github.com/shootercheng/disk/v3/internal/ws"
)

func TestComputeAcceptKey(t *testing.T) {
	// RFC 6455 section 1.3 example vector.
	got := ws.ComputeAcceptKey("dGhlIHNhbXBsZSBub25jZQ==")
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got != want {
		t.Fatalf("ComputeAcceptKey = %q, want %q", got, want)
	}
}

func TestScanStartAndWebSocketStream(t *testing.T) {
	tmpDir := t.TempDir()
	targetDir := filepath.Join(tmpDir, "data")
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		t.Fatal(err)
	}
	sampleFile := filepath.Join(targetDir, "big.bin")
	if err := os.WriteFile(sampleFile, make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}
	scanOut := filepath.Join(tmpDir, "scan.txt")

	st := store.NewEmptyScanStore(scanOut, "", "en")
	if st.ScanLoaded() {
		t.Fatal("expected empty store to have ScanLoaded() == false")
	}

	srv, err := server.New(server.Options{
		Lang:         "en",
		LoopbackOnly: true,
	}, st, store.NewExplainCache(), nil)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Fetch CSRF token and verify scanLoaded is false.
	metaResp, err := http.Get(ts.URL + "/api/meta")
	if err != nil {
		t.Fatal(err)
	}
	defer metaResp.Body.Close()
	var meta struct {
		CSRFToken  string `json:"csrfToken"`
		ScanLoaded bool   `json:"scanLoaded"`
	}
	if err := json.NewDecoder(metaResp.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}
	if meta.ScanLoaded {
		t.Fatal("expected scanLoaded=false before first scan")
	}

	// 2. Connect to WebSocket endpoint using raw stdlib TCP upgrade.
	addr := strings.TrimPrefix(ts.URL, "http://")
	conn, err := (&http.Client{}).Get(ts.URL + "/api/scan/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Body.Close()

	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	wsKey := base64.StdEncoding.EncodeToString(keyBytes)

	rawConn, err := (&netDialer{}).dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer rawConn.Close()
	_ = rawConn.SetDeadline(time.Now().Add(5 * time.Second))

	reqText := "GET /api/ws/scan HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := rawConn.Write([]byte(reqText)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(rawConn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("expected 101 Switching Protocols, got %q (err=%v)", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}

	// 3. Start scan via POST /api/scan/start.
	body := `{"rootPath":"` + filepath.ToSlash(targetDir) + `","thresholdBytes":1024,"parallelism":2,"usageType":"logical","outputPath":"` + filepath.ToSlash(scanOut) + `"}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/scan/start", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Disk-Web-Token", meta.CSRFToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d", resp.StatusCode)
	}

	// 4. Read WebSocket frames until "done".
	sawEntry := false
	sawDone := false
	for !sawDone {
		payload, err := readServerTextFrame(br)
		if err != nil {
			t.Fatalf("read ws frame: %v", err)
		}
		var ev struct {
			Type   string `json:"type"`
			Status string `json:"status"`
			Path   string `json:"path"`
		}
		if err := json.Unmarshal(payload, &ev); err != nil {
			t.Fatalf("invalid json frame %q: %v", string(payload), err)
		}
		if ev.Type == "entry" && strings.Contains(ev.Path, "big.bin") {
			sawEntry = true
		}
		if ev.Type == "done" {
			if ev.Status != "completed" {
				t.Fatalf("expected done status completed, got %q", ev.Status)
			}
			sawDone = true
		}
	}
	if !sawEntry {
		t.Fatal("expected at least one entry frame for big.bin")
	}
	if !st.ScanLoaded() {
		t.Fatal("expected ScanStore to be reloaded and marked ScanLoaded() == true")
	}
}

func readServerTextFrame(br *bufio.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return nil, err
	}
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	payload := make([]byte, length)
	_, err := io.ReadFull(br, payload)
	return payload, err
}
