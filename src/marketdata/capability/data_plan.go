package capability

import "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

func DataPlanPacket(params map[string]any, report resolve.ResolutionReport) Packet {
	note := "按原查询的离线路径检查本机资料"
	return Packet{
		Layer: "frozen", Projection: "data_plan", Params: params, Status: "ok",
		Note: &note, Errors: map[string]string{},
		Data: &Result{CurrentState: report, Gaps: []string{}},
	}
}
