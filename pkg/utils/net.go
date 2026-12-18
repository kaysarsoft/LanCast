package utils

// 通用工具：局域网 IP 探测等。

import "net"

// LanIP 猜测本机在局域网中的 IP：对一个外部地址做 UDP "连接"（不发包），让内核选出出口网卡。
func LanIP() string {
	if c, err := net.Dial("udp4", "10.255.255.255:1"); err == nil {
		defer c.Close()
		if a, ok := c.LocalAddr().(*net.UDPAddr); ok && a.IP != nil && !a.IP.IsLoopback() {
			return a.IP.String()
		}
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
				return ipn.IP.String()
			}
		}
	}
	return ""
}
