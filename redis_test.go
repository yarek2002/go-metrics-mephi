package main

import (
	"bufio"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

type memoryCache struct {
	payload []byte
	err     error
}

func (c *memoryCache) get(context.Context) ([]byte, error) { return c.payload, c.err }
func (c *memoryCache) put(_ context.Context, payload []byte) error {
	c.payload = payload
	return c.err
}

func TestAnalyzeCache(t *testing.T) {
	cache := &memoryCache{}
	service := &service{cache: cache}
	service.latest.Store(&snapshot{Samples: 50})
	handler := service.routes()
	for _, expected := range []string{"MISS", "HIT", "MISS"} {
		if expected == "MISS" && cache.payload != nil {
			cache.err = errors.New("redis unavailable")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/analyze", nil))
		if rec.Code != 200 || rec.Header().Get("X-Cache") != expected ||
			!strings.Contains(rec.Body.String(), `"samples":50`) {
			t.Fatalf("want %s, got %d %v %s", expected, rec.Code, rec.Header(), rec.Body.String())
		}
	}
}

func TestRedisReply(t *testing.T) {
	for _, tc := range []struct {
		reply, payload string
		bad            bool
	}{
		{"+OK\r\n", "", false},
		{"$-1\r\n", "", false},
		{"$2\r\n{}\r\n", "{}", false},
		{"$3\r\n{}", "", true},
		{"$99999\r\n", "", true},
		{"-ERR invalid command\r\n", "", true},
	} {
		got, err := readRedisReply(bufio.NewReader(strings.NewReader(tc.reply)))
		if (err != nil) != tc.bad || string(got) != tc.payload {
			t.Errorf("reply %q: got %q, err=%v", tc.reply, got, err)
		}
	}
}
