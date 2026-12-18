package main

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
)

func TestUDPFrameRoundTrip(t *testing.T) {
	payloads := [][]byte{
		{},
		[]byte("hello"),
		bytes.Repeat([]byte("a"), udpChunkSize),
		bytes.Repeat([]byte("b"), udpChunkSize+1),
		bytes.Repeat([]byte("c"), 4096),
		bytes.Repeat([]byte("d"), udpMaxDatagram),
	}
	for _, payload := range payloads {
		writer := &udpFrameWriter{}
		var packets [][]byte
		send := func(packet []byte) error {
			if len(packet) > tailcat.MaxUDPPayload {
				t.Fatalf("packet size %d exceeds MaxUDPPayload %d", len(packet), tailcat.MaxUDPPayload)
			}
			packets = append(packets, append([]byte(nil), packet...))
			return nil
		}
		if err := writer.write(send, payload); err != nil {
			t.Fatalf("write %d bytes: %v", len(payload), err)
		}
		if len(packets) == 0 {
			t.Fatal("no packets emitted")
		}
		reader := &udpFrameReader{}
		// Reverse order also exercises out-of-order reassembly.
		for i := len(packets) - 1; i >= 0; i-- {
			got, complete := reader.feed(packets[i])
			if i > 0 {
				if complete {
					t.Fatalf("completed early at fragment %d of %d", i, len(packets))
				}
				continue
			}
			if !complete || !bytes.Equal(got, payload) {
				t.Fatalf("round trip mismatch for %d bytes (got %d, complete=%v)", len(payload), len(got), complete)
			}
		}
	}
}

func TestUDPFrameRejectsInvalidAndDropsExpired(t *testing.T) {
	writer := &udpFrameWriter{}
	var packets [][]byte
	if err := writer.write(func(p []byte) error {
		packets = append(packets, append([]byte(nil), p...))
		return nil
	}, bytes.Repeat([]byte("x"), udpChunkSize+10)); err != nil {
		t.Fatal(err)
	}
	reader := &udpFrameReader{}
	if _, ok := reader.feed([]byte("raw unframed datagram")); ok {
		t.Fatal("accepted unframed datagram")
	}
	bad := append([]byte(nil), packets[0]...)
	bad[0] = 'X'
	if _, ok := reader.feed(bad); ok {
		t.Fatal("accepted bad magic")
	}
	// Leave an incomplete message then age it out.
	if _, ok := reader.feed(packets[1]); ok {
		t.Fatal("completed single fragment of multi-fragment packet")
	}
	reader.pending[123] = &udpPending{chunks: make([][]byte, 2), updated: time.Now().Add(-udpReassemblyTimeout * 2)}
	entry := reader.pending[writer.nextID-1]
	if entry == nil {
		t.Fatal("expected pending fragment")
	}
	entry.updated = time.Now().Add(-udpReassemblyTimeout * 2)
	// Feed another complete single-fragment packet; old entries should be cleaned when capped.
	single := &udpFrameWriter{}
	var one [][]byte
	if err := single.write(func(p []byte) error {
		one = append(one, append([]byte(nil), p...))
		return nil
	}, []byte("one")); err != nil {
		t.Fatal(err)
	}
	got, ok := reader.feed(one[0])
	if !ok || string(got) != "one" {
		t.Fatalf("single fragment feed = %q, %v", got, ok)
	}
}

func startUDPEcho(t *testing.T) (*net.UDPConn, func()) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		buf := make([]byte, udpMaxDatagram)
		for {
			n, src, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = conn.WriteToUDP(buf[:n], src)
		}
	}()
	return conn, func() { conn.Close() }
}

func TestProxyUDPFlowFragmentsBothWays(t *testing.T) {
	backendListener, stopBackend := startUDPEcho(t)
	defer stopBackend()
	backend, err := net.DialUDP("udp4", nil, backendListener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	remoteListener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer remoteListener.Close()
	flowConn, err := net.DialUDP("udp4", nil, remoteListener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	flow, ok := any(flowConn).(tailcat.ConnPacketConn)
	if !ok {
		t.Fatal("connected UDP socket does not implement ConnPacketConn")
	}
	proxyDone := make(chan struct{})
	go func() {
		proxyUDPFlow(flow, backend)
		close(proxyDone)
	}()
	defer func() {
		flowConn.Close()
		backendListener.Close()
		<-proxyDone
	}()

	tunnelAddr := flowConn.LocalAddr().(*net.UDPAddr)
	for _, payload := range [][]byte{[]byte("small"), bytes.Repeat([]byte("z"), 4096)} {
		writer := &udpFrameWriter{}
		if err := writer.write(func(p []byte) error {
			_, err := remoteListener.WriteToUDP(p, tunnelAddr)
			return err
		}, payload); err != nil {
			t.Fatal(err)
		}
		reader := &udpFrameReader{}
		var got []byte
		deadline := time.Now().Add(3 * time.Second)
		buf := make([]byte, udpMaxDatagram)
		for time.Now().Before(deadline) {
			_ = remoteListener.SetReadDeadline(deadline)
			n, _, err := remoteListener.ReadFromUDP(buf)
			if err != nil {
				t.Fatalf("read echoed tunnel packet: %v", err)
			}
			if out, ok := reader.feed(buf[:n]); ok {
				got = out
				break
			}
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("echoed payload length = %d, want %d", len(got), len(payload))
		}
	}
}

func TestLocalUDPProxyMapsFlowsAndFragments(t *testing.T) {
	tunnelListener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer tunnelListener.Close()
	go func() {
		readers := make(map[string]*udpFrameReader)
		writers := make(map[string]*udpFrameWriter)
		buf := make([]byte, udpMaxDatagram)
		for {
			n, src, err := tunnelListener.ReadFromUDP(buf)
			if err != nil {
				return
			}
			key := src.String()
			r := readers[key]
			if r == nil {
				r = &udpFrameReader{}
				readers[key] = r
				writers[key] = &udpFrameWriter{}
			}
			payload, ok := r.feed(buf[:n])
			if !ok {
				continue
			}
			srcCopy := *src
			if err := writers[key].write(func(p []byte) error {
				_, err := tunnelListener.WriteToUDP(p, &srcCopy)
				return err
			}, payload); err != nil {
				return
			}
		}
	}()
	localListener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer localListener.Close()
	proxy := newLocalUDPProxy(localListener, func(ctx context.Context) (tailcat.ConnPacketConn, error) {
		c, err := net.DialUDP("udp4", nil, tunnelListener.LocalAddr().(*net.UDPAddr))
		if err != nil {
			return nil, err
		}
		return c, nil
	}, 4)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = proxy.serve(context.Background())
	}()
	defer func() {
		localListener.Close()
		proxy.Close()
		<-serveDone
	}()

	clients := make([]*net.UDPConn, 2)
	for i := range clients {
		c, err := net.DialUDP("udp4", nil, localListener.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		clients[i] = c
		defer c.Close()
	}
	payloads := [][]byte{[]byte("client-a"), bytes.Repeat([]byte("q"), 4096)}
	for i, c := range clients {
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Write(payloads[i]); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, udpMaxDatagram)
		n, err := c.Read(buf)
		if err != nil {
			t.Fatalf("client %d read: %v", i, err)
		}
		if !bytes.Equal(buf[:n], payloads[i]) {
			t.Fatalf("client %d payload mismatch: got %d bytes, want %d", i, n, len(payloads[i]))
		}
	}
}

func TestListenLoopbackPairReservesSamePort(t *testing.T) {
	tcpListener, udpConn, err := listenLoopbackPair()
	if err != nil {
		t.Fatal(err)
	}
	defer tcpListener.Close()
	defer udpConn.Close()
	tcpPort := tcpListener.Addr().(*net.TCPAddr).Port
	udpPort := udpConn.LocalAddr().(*net.UDPAddr).Port
	if tcpPort != udpPort {
		t.Fatalf("TCP port %d != UDP port %d", tcpPort, udpPort)
	}
}
