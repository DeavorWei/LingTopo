package main

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/config"
)

func TestListenWithPortFallbackShiftsPort(t *testing.T) {
	var addresses []string
	ln, err := listenWithPortFallback("127.0.0.1", config.DefaultPort, func(network, address string) (net.Listener, error) {
		addresses = append(addresses, address)
		if len(addresses) <= 2 {
			return nil, errors.New("address already in use")
		}
		return net.Listen(network, "127.0.0.1:0")
	})
	if err != nil {
		t.Fatalf("expected successful fallback listen, got: %v", err)
	}
	defer func() { _ = ln.Close() }()

	want := []string{"127.0.0.1:31943", "127.0.0.1:31944", "127.0.0.1:31945"}
	if !reflect.DeepEqual(addresses, want) {
		t.Fatalf("unexpected bind attempts: got %v, want %v", addresses, want)
	}
}

func TestListenWithPortFallbackFailsAfterFiveConflicts(t *testing.T) {
	var addresses []string
	_, err := listenWithPortFallback("127.0.0.1", config.DefaultPort, func(network, address string) (net.Listener, error) {
		addresses = append(addresses, address)
		return nil, errors.New("address already in use")
	})
	if err == nil {
		t.Fatal("expected startup failure after excessive port conflicts")
	}
	if !strings.Contains(err.Error(), "31948") {
		t.Fatalf("error should report the last attempted port, got: %v", err)
	}

	want := []string{
		"127.0.0.1:31943", "127.0.0.1:31944", "127.0.0.1:31945",
		"127.0.0.1:31946", "127.0.0.1:31947", "127.0.0.1:31948",
	}
	if !reflect.DeepEqual(addresses, want) {
		t.Fatalf("unexpected bind attempts: got %v, want %v", addresses, want)
	}
}

func TestListenWithPortFallbackRandomPortDoesNotRetry(t *testing.T) {
	attempts := 0
	_, err := listenWithPortFallback("127.0.0.1", 0, func(network, address string) (net.Listener, error) {
		attempts++
		return nil, errors.New("bind failed")
	})
	if err == nil {
		t.Fatal("expected error for random-port bind failure")
	}
	if attempts != 1 {
		t.Fatalf("random port should be attempted once, got %d attempts", attempts)
	}
}

func TestListenWithPortFallbackRejectsInvalidPort(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		attempts := 0
		_, err := listenWithPortFallback("127.0.0.1", port, func(network, address string) (net.Listener, error) {
			attempts++
			return nil, errors.New("unexpected call")
		})
		if err == nil || attempts != 0 {
			t.Fatalf("port %d should be rejected without bind attempts, err=%v attempts=%d", port, err, attempts)
		}
	}
}
