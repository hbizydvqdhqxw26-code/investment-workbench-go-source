package data

// imageBedUploadURL 免费公共图床上传端点（img.scdn.io）。
// 参考 https://img.scdn.io/api_docs.php ：POST multipart/form-data，文件字段名 image，
// 成功响应 {"success":true,"url":"https://img.scdn.io/i/xxx.webp"}。
const imageBedUploadURL = "https://img.scdn.io/api/v1.php"

// imageBedUploadMaxSize 图床单图大小上限（服务端会自动压缩转 WebP）
const imageBedUploadMaxSize = 10 * 1024 * 1024
