package data

import (
	"io"
	"time"
)

// ProgressCallback 周期性回调（每 500ms 或下载完成时调用）。
// downloaded: 已下载字节数; total: 总字节数;
// percentage: 0-100; currentSpeed: 瞬时速度(bytes/s); avgSpeed: 平均速度(bytes/s)。
type ProgressCallback func(downloaded, total int64, percentage, currentSpeed, avgSpeed float64)

const progressEmitInterval = 500 * time.Millisecond

// progressReader 包装 io.ReadCloser，在读取过程中追踪进度并周期性调用回调。
type progressReader struct {
	reader        io.ReadCloser
	total         int64
	downloaded    int64
	callback      ProgressCallback
	startTime     time.Time
	lastEmitTime  time.Time
	lastEmitBytes int64
}
