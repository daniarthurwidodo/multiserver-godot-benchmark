// Package games holds the rules of each scenario.
package games

import (
	"mpbench/protocol"
	"mpbench/servers/go/internal/match"
)

// Echo sends every ping back unchanged.
type Echo struct {
	output match.PlayerOutput
}

func NewEcho(output match.PlayerOutput) *Echo { return &Echo{output: output} }

func (echo *Echo) OnJoin(uint32)  {}
func (echo *Echo) OnLeave(uint32) {}

func (echo *Echo) OnPacket(player uint32, packet protocol.Packet, recvAt int64) {
	if packet.Type != protocol.TypePing {
		return
	}
	reply := protocol.Packet{Type: protocol.TypePing, ClientTime: packet.ClientTime, Payload: packet.Payload}
	echo.output.Send(player, reply, recvAt)
}
