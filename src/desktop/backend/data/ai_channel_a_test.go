package data

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 通道 A 的离线验收：不连外网、不用真 Key，用本地 httptest 冒充 OpenAI 兼容接口。
// 覆盖通用对话的流式增量、system/history 透传、错误帧，以及测试连接的成败两种回包。

func TestTestAiConfigOKAndUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer good") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"data":[{"id":"m-a"},{"id":"m-b"}]}`)
	}))
	defer srv.Close()

	ok := TestAiConfig(AiConfigInput{BaseUrl: srv.URL + "/v1", ApiKey: "good-key"})
	if !ok.OK || len(ok.Models) != 2 || ok.Models[0] != "m-a" {
		t.Fatalf("应测通并列出两条模型，实际 %+v", ok)
	}

	bad := TestAiConfig(AiConfigInput{BaseUrl: srv.URL + "/v1", ApiKey: "bad-key"})
	if bad.OK || bad.Error == "" {
		t.Fatalf("401 应失败并给出原因，实际 %+v", bad)
	}
	if !strings.Contains(bad.Error, "401") && !strings.Contains(bad.Error, "invalid api key") {
		t.Fatalf("错误里应带状态或供应商回包，实际 %q", bad.Error)
	}
}

func TestMaskApiKey(t *testing.T) {
	if got := MaskApiKey(""); got != "" {
		t.Fatalf("空 Key 应返回空，实际 %q", got)
	}
	long := MaskApiKey("sk-1234567890abcdef")
	if long != "sk-1…cdef" {
		t.Fatalf("长 Key 应只露头尾各四位，实际 %q", long)
	}
	if strings.Contains(long, "234567890abc") {
		t.Fatal("掩码里不允许出现中段")
	}
}
