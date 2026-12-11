package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"
)

const (
	DefaultModel   = "bge-small-en-v1.5"
	Dimensions     = 384
	MaxQueryLength = 512
	quantScale     = 127
	maxClientBatch = 32
)

type Embedder interface {
	Model() string
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

type TEI struct {
	BaseURL string
	ModelID string
	HTTP    *http.Client
}

func (t TEI) Model() string {
	if t.ModelID == "" {
		return DefaultModel
	}
	return t.ModelID
}

func (t TEI) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += maxClientBatch {
		end := min(start+maxClientBatch, len(texts))
		vectors, err := t.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func (t TEI) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"inputs": texts, "normalize": true, "truncate": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := t.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding server answered HTTP %d", res.StatusCode)
	}
	var vectors [][]float32
	if err := json.Unmarshal(raw, &vectors); err != nil {
		return nil, err
	}
	if len(vectors) != len(texts) {
		return nil, errors.New("embedding server returned the wrong number of vectors")
	}
	return vectors, nil
}

func Quantize(v []float32) []byte {
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		norm = 1
	}
	out := make([]byte, len(v))
	for i, x := range v {
		q := math.Round(float64(x) / norm * quantScale)
		out[i] = byte(int8(max(-quantScale, min(quantScale, q))))
	}
	return out
}

func Dot(a, b []byte) int32 {
	n := min(len(a), len(b))
	var sum int32
	for i := range n {
		sum += int32(int8(a[i])) * int32(int8(b[i]))
	}
	return sum
}

func JobText(title, company, description string) string {
	const maxDescription = 2000
	if r := []rune(description); len(r) > maxDescription {
		description = string(r[:maxDescription])
	}
	return title + "\n" + company + "\n" + description
}
