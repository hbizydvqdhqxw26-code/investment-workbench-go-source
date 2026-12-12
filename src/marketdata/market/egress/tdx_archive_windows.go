package egress

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

type tdxOfficialCurlTransport string

// TDXArchiveClient 返回下载通达信官方档案的客户端。测试替换了 http.DefaultClient.Transport 时用默认客户端。
func TDXArchiveClient() *http.Client {
	if http.DefaultClient.Transport != nil {
		return http.DefaultClient
	}
	root := os.Getenv("SystemRoot")
	curl := filepath.Join(root, "System32", "curl.exe")
	if root != "" && filepath.IsAbs(root) {
		if info, err := os.Stat(curl); err == nil && info.Mode().IsRegular() {
			return &http.Client{Transport: tdxOfficialCurlTransport(curl)}
		}
	}
	return http.DefaultClient
}

func (transport tdxOfficialCurlTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	address, requestRange := request.URL.String(), request.Header.Get("Range")
	var maxBytes int
	connectTimeout := "5"
	switch {
	case address == TDXDayArchiveURL && requestRange != "":
		maxBytes = TDXDayArchiveMaxRange
	case address == TDXShareArchiveURL && requestRange == "":
		maxBytes = TDXShareArchiveMaxBytes
		connectTimeout = "6"
	default:
		return nil, fmt.Errorf("invalid Tongdaxin archive request")
	}
	if request.Method != http.MethodGet {
		return nil, fmt.Errorf("invalid Tongdaxin archive request method")
	}
	// The Windows HTTPS stack and Go's TLS stack behave differently with this
	// CDN. Use the system client only for these public archive endpoints.
	args := []string{"-q", "--silent", "--show-error", "--include", "--raw", "--http1.1",
		"--suppress-connect-headers", "--proto", "=https", "--connect-timeout", connectTimeout,
		"--max-filesize", strconv.Itoa(maxBytes)}
	for _, field := range []string{"Range", "If-Range", "Accept-Encoding", "User-Agent"} {
		if value := request.Header.Get(field); value != "" {
			args = append(args, "--header", field+": "+value)
		}
	}
	args = append(args, "--", address)
	raw, err := transport.run(request, args)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 28 && request.Context().Err() == nil {
		raw, err = transport.run(request, args)
	}
	if err != nil {
		// A changed If-Range can return HTTP 200 with the entire archive.
		// Acknowledge a version change if curl reported the status before
		// enforcing its file size cap. Never pass a failed body to the parser.
		if request.Header.Get("If-Range") != "" && errors.As(err, &exit) && exit.ExitCode() == 63 {
			response, parseErr := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), request)
			if parseErr == nil {
				_ = response.Body.Close()
				if response.StatusCode == http.StatusOK {
					return nil, ErrTDXArchiveChanged
				}
			}
		}
		return nil, fmt.Errorf("Tongdaxin archive request: %w", err)
	}
	return http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), request)
}

func (transport tdxOfficialCurlTransport) run(request *http.Request, args []string) ([]byte, error) {
	cmd := exec.CommandContext(request.Context(), string(transport), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Output()
}
