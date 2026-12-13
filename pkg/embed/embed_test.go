package embed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQuantizePreservesRanking(t *testing.T) {
	query := Quantize([]float32{1, 0, 0})
	near := Quantize([]float32{0.9, 0.1, 0})
	far := Quantize([]float32{0, 1, 0})
	if Dot(query, near) <= Dot(query, far) {
		t.Fatal("the closer vector must score higher")
	}
	if q := Quantize([]float32{3, 4}); int8(q[0]) != 76 || int8(q[1]) != 102 {
		t.Fatalf("quantize normalises first: %v", []int8{int8(q[0]), int8(q[1])})
	}
}

func TestTEIClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Inputs []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		out := make([][]float32, len(body.Inputs))
		for i := range out {
			out[i] = []float32{float32(i), 1}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()
	vecs, err := TEI{BaseURL: srv.URL}.Embed(context.Background(), []string{"a", "b"})
	if err != nil || len(vecs) != 2 || vecs[1][0] != 1 {
		t.Fatalf("%v %v", vecs, err)
	}
}

func TestTEIChunksLargeBatches(t *testing.T) {
	var maxSeen int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Inputs []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Inputs) > maxClientBatch {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		if len(body.Inputs) > maxSeen {
			maxSeen = len(body.Inputs)
		}
		out := make([][]float32, len(body.Inputs))
		for i := range out {
			out[i] = []float32{1}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	texts := make([]string, 70)
	vecs, err := TEI{BaseURL: srv.URL}.Embed(context.Background(), texts)
	if err != nil {
		t.Fatalf("expected chunked success, got %v", err)
	}
	if len(vecs) != len(texts) {
		t.Fatalf("want %d vectors, got %d", len(texts), len(vecs))
	}
	if maxSeen > maxClientBatch {
		t.Fatalf("a request exceeded the client batch cap: %d", maxSeen)
	}
}
