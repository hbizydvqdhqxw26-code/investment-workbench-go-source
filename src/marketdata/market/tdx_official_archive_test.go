package market

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type tdxArchiveTestTransport func(*http.Request) (*http.Response, error)

func (transport tdxArchiveTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

type tdxArchiveMember struct {
	name string
	body []byte
}

func tdxTestArchive(t *testing.T, members ...tdxArchiveMember) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, member := range members {
		method := uint16(zip.Deflate)
		if len(member.body) > 1<<20 {
			method = zip.Store
		}
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: member.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(member.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func tdxRangeResponse(t *testing.T, request *http.Request, archive []byte) *http.Response {
	t.Helper()
	rangeValue := request.Header.Get("Range")
	var start, end int
	if suffix, ok := strings.CutPrefix(rangeValue, "bytes=-"); ok {
		n, err := strconv.Atoi(suffix)
		if err != nil || n <= 0 {
			t.Fatalf("unexpected suffix range: %s", rangeValue)
		}
		start, end = max(0, len(archive)-n), len(archive)-1
	} else {
		n, err := fmt.Sscanf(rangeValue, "bytes=%d-%d", &start, &end)
		if n != 2 || err != nil {
			t.Fatalf("unexpected range: %s", rangeValue)
		}
	}
	if start < 0 || end < start || end >= len(archive) ||
		request.Method != http.MethodGet || request.Header.Get("Accept-Encoding") != "identity" {
		t.Fatalf("unexpected range request: method=%s headers=%v", request.Method, request.Header)
	}
	response := &http.Response{
		StatusCode:    http.StatusPartialContent,
		Header:        make(http.Header),
		Body:          io.NopCloser(bytes.NewReader(archive[start : end+1])),
		ContentLength: int64(end - start + 1),
	}
	response.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(archive)))
	response.Header.Set("ETag", `"fixed-version"`)
	return response
}

func TestTDXOfficialArchiveReadsOnlyRequestedDayMember(t *testing.T) {
	want := bytes.Repeat([]byte{7, 9, 3, 1}, 100)
	archive := tdxTestArchive(t,
		tdxArchiveMember{`VIPDOC\sz\lday\SZ300750.DAY`, want},
		tdxArchiveMember{"sz/lday/sz000001.day", make([]byte, 4<<20)},
		tdxArchiveMember{"sh/lday/sh600519.day", make([]byte, 128)},
	)
	requests, downloaded := 0, int64(0)
	seenRanges := make(map[string]bool)
	client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		rangeValue, validator := request.Header.Get("Range"), request.Header.Get("If-Range")
		if seenRanges[rangeValue] {
			t.Fatalf("re-read cached range: %s", rangeValue)
		}
		seenRanges[rangeValue] = true
		if requests == 1 && (rangeValue != "bytes=-65557" || validator != "") ||
			requests > 1 && validator != `"fixed-version"` {
			t.Fatalf("wrong If-Range sequence: request %d range %q validator %q", requests, rangeValue, validator)
		}
		response := tdxRangeResponse(t, request, archive)
		downloaded += response.ContentLength
		return response, nil
	})}
	got, err := fetchTDXOfficialDayFile(context.Background(), client, tdxOfficialDayArchiveURL, "sz300750")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("target member mismatch: len=%d err=%v", len(got), err)
	}
	if requests != 2 || downloaded >= int64(len(archive))/2 {
		t.Fatalf("expected metadata and target ranges only: requests=%d bytes=%d of %d", requests, downloaded, len(archive))
	}
}

func TestTDXOfficialArchiveReusesVerifiedDirectoryAcrossStocks(t *testing.T) {
	first, second, corrected := []byte("Ningde"), []byte("Bona"), []byte("Bona corrected")
	members := []tdxArchiveMember{
		{"sz/lday/sz300750.day", first},
		{"sz/lday/sz001330.day", second},
		{"padding", make([]byte, 2<<20)},
	}
	for i := 0; i < 700; i++ {
		members = append(members, tdxArchiveMember{fmt.Sprintf("%04d-%s", i, strings.Repeat("x", 80)), []byte{1}})
	}
	archive := tdxTestArchive(t, members...)
	members[1].body = corrected
	replacement := tdxTestArchive(t, members...)
	version := `"fixed-version"`
	var ranges []string
	client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
		ranges = append(ranges, request.Header.Get("Range"))
		if validator := request.Header.Get("If-Range"); validator != "" && validator != version {
			return &http.Response{StatusCode: http.StatusOK, Body: tdxUnreadResponseBody{}}, nil
		}
		response := tdxRangeResponse(t, request, archive)
		response.Header.Set("ETag", version)
		return response, nil
	})}
	var cache tdxOfficialDayDirectoryCache
	ctx := context.Background()
	got, err := cache.readDayMember(ctx, client, "sz300750", time.Now())
	if err != nil || !bytes.Equal(got, first) || len(ranges) != 3 {
		t.Fatalf("cold read should fetch tail, directory and member: data=%q err=%v ranges=%v", got, err, ranges)
	}
	got, err = cache.readDayMember(ctx, client, "sz001330", time.Now())
	if err != nil || !bytes.Equal(got, second) || len(ranges) != 4 || strings.HasPrefix(ranges[3], "bytes=-") {
		t.Fatalf("next stock should fetch only its member: data=%q err=%v ranges=%v", got, err, ranges)
	}
	archive, version = replacement, `"replacement"`
	got, err = cache.readDayMember(ctx, client, "sz001330", time.Now())
	if err != nil || !bytes.Equal(got, corrected) || len(ranges) != 8 || !strings.HasPrefix(ranges[5], "bytes=-") {
		t.Fatalf("archive version change should replace the index and load corrected data: data=%q err=%v ranges=%v", got, err, ranges)
	}
}

func TestTDXOfficialArchiveSupportsLastModifiedAndZIP64(t *testing.T) {
	want := []byte("test-day-content")
	classic := tdxTestArchive(t, tdxArchiveMember{"sh/lday/sh600519.day", want},
		tdxArchiveMember{"filler.day", make([]byte, 2<<20)})
	eocd := bytes.Clone(classic[len(classic)-22:])
	zip64Position := len(classic) - 22
	u16, u32, u64 := binary.LittleEndian.PutUint16, binary.LittleEndian.PutUint32, binary.LittleEndian.PutUint64
	zip64 := make([]byte, 56)
	u32(zip64[:4], 0x06064b50)
	u64(zip64[4:], 44)
	u16(zip64[12:], 45)
	u16(zip64[14:], 45)
	u64(zip64[24:], 2)
	u64(zip64[32:], 2)
	u64(zip64[40:], uint64(binary.LittleEndian.Uint32(eocd[12:])))
	u64(zip64[48:], uint64(binary.LittleEndian.Uint32(eocd[16:])))
	locator := make([]byte, 20)
	u32(locator[:4], 0x07064b50)
	u64(locator[8:], uint64(zip64Position))
	u32(locator[16:], 1)
	u16(eocd[8:], 0xffff)
	u16(eocd[10:], 0xffff)
	u32(eocd[12:], 0xffffffff)
	u32(eocd[16:], 0xffffffff)
	archive := bytes.Join([][]byte{classic[:zip64Position], zip64, locator, eocd}, nil)
	const modified = "Thu, 19 Nov 2026 07:00:00 GMT"
	client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Range") != "bytes=-65557" && request.Header.Get("If-Range") != modified {
			t.Fatal("weak ETag must not be sent in If-Range")
		}
		response := tdxRangeResponse(t, request, archive)
		response.Header.Set("ETag", `W/"weak-version"`)
		response.Header.Set("Last-Modified", modified)
		return response, nil
	})}
	got, err := fetchTDXOfficialDayFile(context.Background(), client, tdxOfficialDayArchiveURL, "sh600519")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("ZIP64 or Last-Modified failed: %q %v", got, err)
	}
}

type tdxUnreadResponseBody struct{ t *testing.T }

func (b tdxUnreadResponseBody) Read([]byte) (int, error) {
	b.t.Fatal("attempted to read non-range response body")
	return 0, io.EOF
}

func (tdxUnreadResponseBody) Close() error { return nil }

func TestTDXOfficialArchiveRejectsInvalidRangeResponses(t *testing.T) {
	archive := tdxTestArchive(t, tdxArchiveMember{"sh600519.day", []byte("price")},
		tdxArchiveMember{"filler.day", make([]byte, 2<<20)})
	for _, tc := range []struct {
		name       string
		at         int
		modify     func(*http.Response)
		wantReason string
	}{
		{"bootstrap full download", 1, func(r *http.Response) {
			r.StatusCode = http.StatusOK
			r.Body = tdxUnreadResponseBody{t}
		}, "HTTP 200"},
		{"replacement full download", 2, func(r *http.Response) {
			r.StatusCode = http.StatusOK
			r.Body = tdxUnreadResponseBody{t}
		}, "HTTP 200"},
		{"redirect", 1, func(r *http.Response) {
			r.StatusCode = http.StatusTemporaryRedirect
			r.Header.Set("Location", "https://unexpected.invalid/whole.zip")
			r.Body = tdxUnreadResponseBody{t}
		}, "HTTP 307"},
		{"wrong range", 1, func(r *http.Response) {
			r.Header.Set("Content-Range", "bytes 1-1/200")
		}, "Content-Range"},
		{"wrong total", 2, func(r *http.Response) {
			value := r.Header.Get("Content-Range")
			r.Header.Set("Content-Range", strings.Split(value, "/")[0]+"/999999")
		}, "Content-Range"},
		{"unknown version", 1, func(r *http.Response) {
			r.Header.Set("ETag", `W/"weak-without-date"`)
		}, "version validator"},
		{"changed ETag", 2, func(r *http.Response) {
			r.Header.Set("ETag", `"new-version"`)
		}, "ETag changed"},
		{"encoded body", 1, func(r *http.Response) {
			r.Header.Set("Content-Encoding", "gzip")
		}, "encoded bytes"},
		{"truncated body", 1, func(r *http.Response) {
			r.ContentLength = -1
			r.Body = io.NopCloser(strings.NewReader(""))
		}, "range"},
		{"overlong body", 1, func(r *http.Response) {
			r.ContentLength = -1
			r.Body = io.NopCloser(strings.NewReader("123"))
		}, "range"},
	} {
		t.Run(tc.name, func(sub *testing.T) {
			calls := 0
			client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
				calls++
				resp := tdxRangeResponse(sub, request, archive)
				if calls == tc.at {
					tc.modify(resp)
				}
				return resp, nil
			})}
			got, err := fetchTDXOfficialDayFile(context.Background(), client, tdxOfficialDayArchiveURL, "sh600519")
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.wantReason) || calls != tc.at {
				sub.Fatalf("expected stopped request %d and %q, got payload %q and %v after %d", tc.at, tc.wantReason, got, err, calls)
			}
		})
	}
}

func TestTDXOfficialArchiveRejectsUnsafeMembersBeforeInflation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		members    []tdxArchiveMember
		wantReason string
	}{
		{"absent", []tdxArchiveMember{{"test.txt", []byte("abc")}}, "entry unavailable"},
		{"duplicate", []tdxArchiveMember{{"a/sh600519.day", []byte("abc")}, {"b/sh600519.day", []byte("xyz")}}, "duplicate"},
		{"oversized", []tdxArchiveMember{{"sh600519.day", make([]byte, tdxOfficialMaxDayBytes+1)}}, "invalid TDX day archive entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			archive := tdxTestArchive(t, tc.members...)
			client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
				return tdxRangeResponse(t, request, archive), nil
			})}
			got, err := fetchTDXOfficialDayFile(context.Background(), client, tdxOfficialDayArchiveURL, "sh600519")
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.wantReason) {
				t.Fatalf("expected %q, got len=%d and %v", tc.wantReason, len(got), err)
			}
		})
	}
}

func TestTDXOfficialArchiveHonorsCallerDeadline(t *testing.T) {
	client := &http.Client{Transport: tdxArchiveTestTransport(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	got, err := fetchTDXOfficialDayFile(ctx, client, tdxOfficialDayArchiveURL, "sh600519")
	if got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("caller deadline was not propagated: %v", err)
	}
}

func fetchTDXOfficialDayFile(ctx context.Context, client *http.Client, url, stock string) ([]byte, error) {
	remote := newTDXZIPReader(ctx, client, url)
	count, err := remote.loadDirectory()
	if err != nil {
		return nil, err
	}
	return remote.readDayMember(stock, count)
}
