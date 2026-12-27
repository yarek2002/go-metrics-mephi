package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const cacheTimeout = 50 * time.Millisecond

// redisCache uses the two RESP commands needed for a bounded, expiring cache.
type redisCache struct {
	address string
	key     string
}

func (c redisCache) get(ctx context.Context) ([]byte, error) {
	return c.command(ctx, "GET", c.key)
}

func (c redisCache) put(ctx context.Context, payload []byte) error {
	_, err := c.command(ctx, "SET", c.key, string(payload), "EX", "1")
	return err
}

func (c redisCache) command(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", c.address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}

	var request strings.Builder
	fmt.Fprintf(&request, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&request, "$%d\r\n%s\r\n", len(arg), arg)
	}
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return nil, err
	}
	return readRedisReply(bufio.NewReaderSize(conn, 256))
}

func readRedisReply(reader *bufio.Reader) ([]byte, error) {
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, fmt.Errorf("invalid Redis response")
	}
	switch string(line) {
	case "+OK\r\n", "$-1\r\n":
		return nil, nil
	}
	if line[0] != '$' {
		return nil, fmt.Errorf("unexpected Redis response")
	}
	size, err := strconv.Atoi(string(line[1 : len(line)-2]))
	if err != nil || size < 0 || size > 4096 {
		return nil, fmt.Errorf("invalid Redis bulk length")
	}
	payload := make([]byte, size+2)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	if string(payload[size:]) != "\r\n" {
		return nil, fmt.Errorf("invalid Redis bulk terminator")
	}
	return payload[:size], nil
}
