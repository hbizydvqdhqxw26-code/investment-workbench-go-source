package main

import "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"

// GetPoolScreenPresets 筛选清单：预设（名字/批次/口径/依赖）、可过滤字段、运算符与题材分组规则。
// 前端筛选栏按这份清单渲染，不在前端另写一份预设表（SC-04/SC-05）。
func (a *App) GetPoolScreenPresets() capability.PoolScreenPresets {
	return capability.PoolScreenPresetList()
}

// ScreenPool 一次命名筛选。前端命令 pool.screen 与侧栏工具 wb_screen_pool 都调这里。
// preset 为空时用 pool + filters 自定；缺数据返回 unavailable 与原因，命中 0 家返回 empty。
func (a *App) ScreenPool(q capability.ScreenQuery) capability.ScreenResult {
	return capability.ScreenPool(q)
}
