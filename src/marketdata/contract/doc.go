// Package contract 工作台口径契约（R-WB-204）的 Go 侧唯一实现。
//
// 一条规则对应一个函数、一份共用样例、一道检查（契约 §1）：
//   - 时点 C01：NormalizeAsOf
//   - 证券代码 C02：NormalizeCode
//   - 数值 C03：Num
//   - 单位 C04：BaseUnits / UnitVocabulary
//   - 数据包外壳 C06：ValidatePacket
//
// 样例在 go-stock-src/contracts/vectors/*.json，由本包的测试直接读仓内文件逐条断言（G1），
// 前端 TS 实现读同一份样例。发现样例有错时在回执里给反例交回 Router，不改样例迁就代码。
package contract
