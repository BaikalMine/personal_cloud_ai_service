package loratraining

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCheckpointProfileProtocolJSONCompatibility(t *testing.T) {
	for _, tc := range []struct {
		json string
		want int
	}{{`{"id":"old","ready":true}`, 0}, {`{"id":"new","ready":true,"checkpoints_protocol":1}`, 1}} {
		var p Profile
		if err := json.Unmarshal([]byte(tc.json), &p); err != nil || p.CheckpointsProtocol != tc.want {
			t.Fatalf("profile: %+v %v", p, err)
		}
	}
	data, _ := json.Marshal(Profile{})
	if strings.Contains(string(data), "checkpoints_protocol") {
		t.Fatal("zero capability must be omitted")
	}
}

func TestInspectCheckpointsClient(t *testing.T) {
	token := strings.Repeat("x", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/jobs/job/checkpoints" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"protocol_version":1,"job_id":"job","checkpoints":[{"step":401,"name":"portrait-step00000401.safetensors","bytes":42,"sha256":"` + strings.Repeat("a", 64) + `","state":"verified"}]}`))
	}))
	defer server.Close()
	url, _ := url.Parse(server.URL)
	client := NewClient(url, token)
	result, err := client.InspectCheckpoints(context.Background(), "job")
	if err != nil || len(result.Checkpoints) != 1 || result.Checkpoints[0].State != "verified" {
		t.Fatalf("result: %+v %v", result, err)
	}
}
