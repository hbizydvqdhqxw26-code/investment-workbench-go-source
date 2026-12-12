package data

// Legacy outputs remain in the frozen golden and diff; no parallel implementation remains live.
var liveCodeFormats = map[string]func(string) codeFormatValue{}
