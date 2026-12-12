package egress

import "errors"

// 通达信官方公开档案（日线全量包、股本 gbbq）。Windows 上经系统 curl 下载（见 tdx_archive_windows.go），
// 所以地址与大小上限登记在这里，下载方引用同一组常量。
const (
	TDXDayArchiveURL        = "https://data.tdx.com.cn/vipdoc/hsjday.zip"
	TDXShareArchiveURL      = "https://www.tdx.com.cn/products/data/data/dbf/gbbq.zip"
	TDXDayArchiveMaxRange   = 12 << 20 // 日线包按 Range 取单个成员，单次上限
	TDXShareArchiveMaxBytes = 16 << 20
)

// ErrTDXArchiveChanged 档案在两次请求之间换了版本（ETag、修改时间或 If-Range 整包返回）。
var ErrTDXArchiveChanged = errors.New("TDX archive version changed")
