package resolve

import (
	"encoding/base64"
	"fmt"
	"testing"
)

// Both cases return exactly the same bytes. The legacy case includes the old
// base64 allocation/decoding; the new native BLOB does not.
func BenchmarkStoredPayloadDecode(b *testing.B) {
	var body []byte
	for i := 0; i < 15000; i++ {
		body = fmt.Appendf(body, "{\"code\":%d,\"close\":%.2f,\"amount\":%d}\n", 600000+i, float64(i)/137, 123456789+i*997)
	}
	packed, err := compressPayload(body)
	if err != nil {
		b.Fatal(err)
	}
	for name, payload := range map[string][]byte{"native_blob": packed, "legacy_base64": []byte(base64.StdEncoding.EncodeToString(packed))} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				decoded, err := decodeStoredPayload(payload, true)
				if err != nil || len(decoded) != len(body) {
					b.Fatal("decode mismatch", err)
				}
			}
		})
	}
}
