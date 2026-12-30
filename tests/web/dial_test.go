package tests

import "net"

type netDialer struct{}

func (netDialer) dial(addr string) (net.Conn, error) {
	return net.Dial("tcp", addr)
}
