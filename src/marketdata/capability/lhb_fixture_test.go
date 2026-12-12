package capability

import "errors"

// errLHBFixture 模拟龙虎榜上游请求失败。
var errLHBFixture = errors.New("lhb fixture: upstream unavailable")
