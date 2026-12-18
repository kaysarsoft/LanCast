package conf

// 访问码随机生成（用于后台开启访问码但没填内容时自动生成 6 位码）。

import "crypto/rand"

// GenerateToken 生成随机 6 位访问码（去掉 i l o 0 1 等易混淆字符）。
func GenerateToken() string {
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "share8"
	}
	out := make([]byte, len(b))
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}
