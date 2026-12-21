//go:build darwin

package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"toolazy/src/internal/mac"
)

// Audio never uses the chat endpoint, its credentials, or a redirected URL.
var audioHTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func audioRequest(ctx context.Context, path, contentType string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", "http://127.0.0.1:11434/v1/audio/"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	res, err := audioHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return nil, fmt.Errorf("Ollama %s: %s %s", path, res.Status, bytes.TrimSpace(msg))
	}
	return io.ReadAll(io.LimitReader(res.Body, 32<<20))
}

// Ollama streams a standard 44-byte PCM header with unknown length fields.
// Write actual lengths when submitting a finished recording.
func wave(samples []int16) []byte {
	b := make([]byte, 44+2*len(samples))
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	le := binary.LittleEndian
	le.PutUint32(b[4:], uint32(len(b)-8))
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 1)
	le.PutUint32(b[24:], mac.AudioRate)
	le.PutUint32(b[28:], mac.AudioRate*2)
	le.PutUint16(b[32:], 2)
	le.PutUint16(b[34:], 16)
	le.PutUint32(b[40:], uint32(len(b)-44))
	for i, s := range samples {
		le.PutUint16(b[44+2*i:], uint16(s))
	}
	return b
}

func phonon(ctx context.Context, text string) ([]int16, error) {
	body, err := json.Marshal(map[string]string{"model": "phonon", "voice": "default", "input": text, "response_format": "wav"})
	if err != nil {
		return nil, err
	}
	b, err := audioRequest(ctx, "speech", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(b) <= 44 || len(b)%2 != 0 || string(b[:4]) != "RIFF" || !bytes.Equal(b[8:40], wave(nil)[8:40]) {
		return nil, fmt.Errorf("phonon returned invalid audio, expected 24 kHz mono PCM16 WAV")
	}
	pcm := make([]int16, (len(b)-44)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(b[44+2*i:]))
	}
	return pcm, nil
}

func transcribe(ctx context.Context, samples []int16) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("model", "lfm3-audio"); err != nil {
		return "", err
	}
	file, err := w.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", err
	}
	if _, err = file.Write(wave(samples)); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	data, err := audioRequest(ctx, "transcriptions", w.FormDataContentType(), &body)
	if err != nil {
		return "", err
	}
	var result struct{ Text string }
	if err = json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Text), nil
}
