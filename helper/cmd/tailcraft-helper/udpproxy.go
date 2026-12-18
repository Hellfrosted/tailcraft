package main

import (
	"context"
	"encoding/binary"
	"errors"
	"log"
	"net"
	"sync"
	"time"

	"github.com/tailscale/tailcat"
)

const (
	udpFrameHeader       = 12
	udpMaxDatagram       = 65535
	udpChunkSize         = tailcat.MaxUDPPayload - udpFrameHeader
	udpMaxFragments      = (udpMaxDatagram + udpChunkSize - 1) / udpChunkSize
	udpReassemblyTimeout = 2 * time.Second
	udpDialTimeout       = 15 * time.Second
)

var udpFrameMagic = [4]byte{'T', 'C', 'U', '1'}

// udpFrameWriter splits one datagram into fragments that fit Tailcat's tunnel
// MTU, preserving datagram boundaries across the tunnel.
type udpFrameWriter struct {
	nextID uint32
	buf    []byte
}

func (w *udpFrameWriter) write(send func([]byte) error, payload []byte) error {
	if len(payload) > udpMaxDatagram {
		return errors.New("UDP datagram exceeds maximum size")
	}
	count := (len(payload) + udpChunkSize - 1) / udpChunkSize
	if count == 0 {
		count = 1
	}
	if count > udpMaxFragments {
		return errors.New("UDP datagram requires too many fragments")
	}
	msgID := w.nextID
	w.nextID++
	if len(w.buf) < tailcat.MaxUDPPayload {
		w.buf = make([]byte, tailcat.MaxUDPPayload)
	}
	for i := 0; i < count; i++ {
		start := i * udpChunkSize
		end := start + udpChunkSize
		if end > len(payload) {
			end = len(payload)
		}
		packet := w.buf[:udpFrameHeader+end-start]
		copy(packet[:4], udpFrameMagic[:])
		binary.BigEndian.PutUint32(packet[4:8], msgID)
		binary.BigEndian.PutUint16(packet[8:10], uint16(i))
		binary.BigEndian.PutUint16(packet[10:12], uint16(count))
		copy(packet[udpFrameHeader:], payload[start:end])
		if err := send(packet); err != nil {
			return err
		}
	}
	return nil
}

type udpPending struct {
	chunks  [][]byte
	updated time.Time
}

// udpFrameReader reassembles framed datagrams from one tunnel flow.
type udpFrameReader struct {
	pending map[uint32]*udpPending
}

func parseUDPFrame(packet []byte) (msgID uint32, index, count uint16, data []byte, ok bool) {
	if len(packet) < udpFrameHeader {
		return 0, 0, 0, nil, false
	}
	if packet[0] != udpFrameMagic[0] || packet[1] != udpFrameMagic[1] ||
		packet[2] != udpFrameMagic[2] || packet[3] != udpFrameMagic[3] {
		return 0, 0, 0, nil, false
	}
	msgID = binary.BigEndian.Uint32(packet[4:8])
	index = binary.BigEndian.Uint16(packet[8:10])
	count = binary.BigEndian.Uint16(packet[10:12])
	if count == 0 || count > udpMaxFragments || index >= count {
		return 0, 0, 0, nil, false
	}
	data = packet[udpFrameHeader:]
	if len(data) > udpChunkSize {
		return 0, 0, 0, nil, false
	}
	return msgID, index, count, data, true
}

func (r *udpFrameReader) feed(packet []byte) ([]byte, bool) {
	msgID, index, count, data, ok := parseUDPFrame(packet)
	if !ok {
		return nil, false
	}
	if count == 1 {
		return append([]byte(nil), data...), true
	}
	now := time.Now()
	if r.pending == nil {
		r.pending = make(map[uint32]*udpPending)
	}
	entry := r.pending[msgID]
	if entry == nil {
		// Bound memory if many incomplete datagrams stop arriving.
		if len(r.pending) >= 128 {
			for id, p := range r.pending {
				if now.Sub(p.updated) > udpReassemblyTimeout {
					delete(r.pending, id)
				}
			}
			if len(r.pending) >= 128 {
				return nil, false
			}
		}
		entry = &udpPending{chunks: make([][]byte, count)}
		r.pending[msgID] = entry
	}
	if len(entry.chunks) != int(count) {
		delete(r.pending, msgID)
		return nil, false
	}
	entry.updated = now
	if entry.chunks[index] != nil {
		return nil, false
	}
	entry.chunks[index] = append([]byte(nil), data...)
	complete := true
	total := 0
	for _, chunk := range entry.chunks {
		if chunk == nil {
			complete = false
			break
		}
		total += len(chunk)
	}
	if !complete {
		return nil, false
	}
	out := make([]byte, 0, total)
	for _, chunk := range entry.chunks {
		out = append(out, chunk...)
	}
	delete(r.pending, msgID)
	return out, true
}

// proxyUDPFlow forwards a Tailcat UDP flow to a connected backend UDP socket
// in both directions until either side closes or fails.
func proxyUDPFlow(flow tailcat.ConnPacketConn, backend *net.UDPConn) {
	done := make(chan struct{}, 2)
	go func() {
		defer func() { done <- struct{}{} }()
		reader := &udpFrameReader{}
		buf := make([]byte, udpMaxDatagram)
		for {
			n, err := flow.Read(buf)
			if err != nil {
				return
			}
			payload, ok := reader.feed(buf[:n])
			if !ok {
				continue
			}
			if _, err := backend.Write(payload); err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { done <- struct{}{} }()
		writer := &udpFrameWriter{}
		buf := make([]byte, udpMaxDatagram)
		send := func(packet []byte) error {
			_, err := flow.Write(packet)
			return err
		}
		for {
			n, err := backend.Read(buf)
			if err != nil {
				return
			}
			if err := writer.write(send, buf[:n]); err != nil {
				return
			}
		}
	}()
	<-done
	flow.Close()
	backend.Close()
	<-done
}

type localUDPFlow struct {
	key    string
	src    *net.UDPAddr
	tunnel tailcat.ConnPacketConn
	writer udpFrameWriter // only the local UDP reader goroutine writes
}

// localUDPProxy listens on the loopback UDP port shared with the join TCP
// listener and maps each local sender address to its own Tailcat UDP flow.
type localUDPProxy struct {
	local    *net.UDPConn
	dial     func(context.Context) (tailcat.ConnPacketConn, error)
	maxFlows int

	mu      sync.Mutex
	closed  bool
	flows   map[string]*localUDPFlow
	flowWG  sync.WaitGroup
	closeWG sync.Once
}

func newLocalUDPProxy(local *net.UDPConn, dial func(context.Context) (tailcat.ConnPacketConn, error), maxFlows int) *localUDPProxy {
	return &localUDPProxy{local: local, dial: dial, maxFlows: maxFlows, flows: make(map[string]*localUDPFlow)}
}

func (p *localUDPProxy) serve(ctx context.Context) error {
	buf := make([]byte, udpMaxDatagram)
	for {
		n, src, err := p.local.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		key := src.String()
		flow, ok := p.flow(key)
		if !ok {
			flow, ok = p.openFlow(ctx, key, src)
			if !ok {
				continue
			}
		}
		err = flow.writer.write(func(packet []byte) error {
			_, err := flow.tunnel.Write(packet)
			return err
		}, buf[:n])
		if err != nil {
			log.Printf("forward local Minecraft UDP: %v", err)
			p.removeFlow(flow)
		}
	}
}

func (p *localUDPProxy) flow(key string) (*localUDPFlow, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, false
	}
	f := p.flows[key]
	return f, f != nil
}

func (p *localUDPProxy) openFlow(ctx context.Context, key string, src *net.UDPAddr) (*localUDPFlow, bool) {
	p.mu.Lock()
	if p.closed || len(p.flows) >= p.maxFlows {
		p.mu.Unlock()
		return nil, false
	}
	p.mu.Unlock()

	dialCtx, cancel := context.WithTimeout(ctx, udpDialTimeout)
	tunnel, err := p.dial(dialCtx)
	cancel()
	if err != nil {
		log.Printf("dial remote Minecraft UDP port: %v", err)
		return nil, false
	}
	flow := &localUDPFlow{key: key, src: src, tunnel: tunnel}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		tunnel.Close()
		return nil, false
	}
	if existing := p.flows[key]; existing != nil {
		p.mu.Unlock()
		tunnel.Close()
		return existing, true
	}
	p.flows[key] = flow
	p.flowWG.Add(1)
	p.mu.Unlock()
	go p.readResponses(flow)
	return flow, true
}

func (p *localUDPProxy) readResponses(flow *localUDPFlow) {
	defer p.flowWG.Done()
	defer flow.tunnel.Close()
	reader := &udpFrameReader{}
	buf := make([]byte, udpMaxDatagram)
	for {
		n, err := flow.tunnel.Read(buf)
		if err != nil {
			p.removeFlow(flow)
			return
		}
		payload, ok := reader.feed(buf[:n])
		if !ok {
			continue
		}
		if _, err := p.local.WriteToUDP(payload, flow.src); err != nil {
			p.removeFlow(flow)
			return
		}
	}
}

func (p *localUDPProxy) removeFlow(flow *localUDPFlow) {
	p.mu.Lock()
	if p.flows[flow.key] == flow {
		delete(p.flows, flow.key)
	}
	p.mu.Unlock()
	flow.tunnel.Close()
}

func (p *localUDPProxy) Close() {
	p.closeWG.Do(func() {
		p.mu.Lock()
		p.closed = true
		flows := make([]*localUDPFlow, 0, len(p.flows))
		for key, flow := range p.flows {
			delete(p.flows, key)
			flows = append(flows, flow)
		}
		p.mu.Unlock()
		for _, flow := range flows {
			flow.tunnel.Close()
		}
		p.flowWG.Wait()
	})
}

// listenLoopbackPair reserves a loopback TCP port and binds UDP on the same
// port, which Sable derives from Minecraft's remote server address.
func listenLoopbackPair() (net.Listener, *net.UDPConn, error) {
	for i := 0; i < 16; i++ {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return nil, nil, err
		}
		port := listener.Addr().(*net.TCPAddr).Port
		udpConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err == nil {
			return listener, udpConn, nil
		}
		listener.Close()
	}
	return nil, nil, errors.New("could not reserve matching loopback TCP and UDP ports")
}
