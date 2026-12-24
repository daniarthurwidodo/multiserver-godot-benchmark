package e2e

import (
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"mpbench/protocol"
)

const (
	lossPercent      = 5
	percentScale     = 100
	proxyBufferBytes = protocol.MaxPacketBytes + 1
)

// lossyProxy sits between one UDP client and the server and drops packets in both directions.
// The seeded random source makes the loss pattern repeatable for a given packet order.
type lossyProxy struct {
	front, back *net.UDPConn
	mutex       sync.Mutex
	random      *rand.Rand
	clientAddr  *net.UDPAddr
	dropped     atomic.Int64
	group       sync.WaitGroup
}

func newLossyProxy(t *testing.T, serverAddress string, seed uint64) *lossyProxy {
	t.Helper()
	remote, err := net.ResolveUDPAddr("udp", serverAddress)
	if err != nil {
		t.Fatal(err)
	}
	back, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		t.Fatal(err)
	}
	front, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	proxy := &lossyProxy{front: front, back: back, random: rand.New(rand.NewPCG(seed, seed))}
	proxy.group.Add(2)
	go proxy.relayToServer()
	go proxy.relayToClient()
	t.Cleanup(proxy.close)
	return proxy
}

func (p *lossyProxy) address() string { return p.front.LocalAddr().String() }

func (p *lossyProxy) close() {
	p.front.Close()
	p.back.Close()
	p.group.Wait()
}

// shouldDrop decides the fate of one packet and counts the drops.
func (p *lossyProxy) shouldDrop() bool {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	isDropped := p.random.IntN(percentScale) < lossPercent
	if isDropped {
		p.dropped.Add(1)
	}
	return isDropped
}

func (p *lossyProxy) relayToServer() {
	defer p.group.Done()
	buffer := make([]byte, proxyBufferBytes)
	for {
		size, from, err := p.front.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		p.mutex.Lock()
		p.clientAddr = from
		p.mutex.Unlock()
		if !p.shouldDrop() {
			p.back.Write(buffer[:size])
		}
	}
}

func (p *lossyProxy) relayToClient() {
	defer p.group.Done()
	buffer := make([]byte, proxyBufferBytes)
	for {
		size, err := p.back.Read(buffer)
		if err != nil {
			return
		}
		p.mutex.Lock()
		client := p.clientAddr
		p.mutex.Unlock()
		if client != nil && !p.shouldDrop() {
			p.front.WriteToUDP(buffer[:size], client)
		}
	}
}
