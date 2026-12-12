package data

// export_table_api.go — 通用表格 Excel 导出。
//
// 供前端把「指标选股」「形态选股」等表格数据（含二级表头）导出为 .xlsx：
// 前端传列定义（ExportTableColumn）+ 行数据（map），本模块用 excelize 生成
// 表头（加粗灰底，二级表头合并单元格）+ 数据行，App 层弹保存框落盘。
//
// Wails 绑定规则：所有 struct 一律具名（见项目约定，匿名 struct 会导致
// wailsjs/go/models.ts 生成非法代码）。

// ExportTableColumn 导出表格列定义。
// Children 非空时为二级表头（父表头跨列合并，子表头占第二行）。
type ExportTableColumn struct {
	Title    string              `json:"title"`
	Key      string              `json:"key"`
	Children []ExportTableColumn `json:"children,omitempty"`
}

// ExportTableData 导出表格数据。
type ExportTableData struct {
	SheetName string                   `json:"sheetName"` // 工作表名，空则用"选股结果"
	Columns   []ExportTableColumn      `json:"columns"`   // 列定义（含二级表头）
	Rows      []map[string]interface{} `json:"rows"`      // 行数据，按列 Key 取值
}
