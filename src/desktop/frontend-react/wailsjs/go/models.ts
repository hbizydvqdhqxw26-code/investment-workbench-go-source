export namespace acpclient {
	
	export class AgentDeclaration {
	    ID: string;
	    Name: string;
	    RegistryID: string;
	    Argv: string[];
	    Stage: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentDeclaration(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Name = source["Name"];
	        this.RegistryID = source["RegistryID"];
	        this.Argv = source["Argv"];
	        this.Stage = source["Stage"];
	    }
	}
	export class AgentProbeStatus {
	    id: string;
	    name: string;
	    registry_id?: string;
	    argv: string[];
	    stage: string;
	    available: boolean;
	    executable_path?: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentProbeStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.registry_id = source["registry_id"];
	        this.argv = source["argv"];
	        this.stage = source["stage"];
	        this.available = source["available"];
	        this.executable_path = source["executable_path"];
	        this.reason = source["reason"];
	    }
	}
	export class LaunchSpec {
	    Argv: string[];
	    CWD: string;
	    Env: Record<string, string>;
	    ProxyEnv: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new LaunchSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Argv = source["Argv"];
	        this.CWD = source["CWD"];
	        this.Env = source["Env"];
	        this.ProxyEnv = source["ProxyEnv"];
	    }
	}

}

export namespace board {
	
	export class SectorAnchor {
	    symbol_code: string;
	    symbol_name: string;
	    article_id: number;
	    c_time: string;
	    float: string;
	
	    static createFrom(source: any = {}) {
	        return new SectorAnchor(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.symbol_code = source["symbol_code"];
	        this.symbol_name = source["symbol_name"];
	        this.article_id = source["article_id"];
	        this.c_time = source["c_time"];
	        this.float = source["float"];
	    }
	}

}

export namespace capability {
	
	export class BoardEvent {
	    time: string;
	    kind: string;
	    dir?: string;
	    code?: string;
	    name?: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new BoardEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.kind = source["kind"];
	        this.dir = source["dir"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.text = source["text"];
	    }
	}
	export class BoardMemberSummary {
	    count: number;
	    up: number;
	    down: number;
	    flat: number;
	    follow: number;
	    limit_up: number;
	    broken: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardMemberSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.count = source["count"];
	        this.up = source["up"];
	        this.down = source["down"];
	        this.flat = source["flat"];
	        this.follow = source["follow"];
	        this.limit_up = source["limit_up"];
	        this.broken = source["broken"];
	    }
	}
	export class BoardMember {
	    code: string;
	    name: string;
	    price?: number;
	    pre_close?: number;
	    change_pct?: number;
	    amount?: number;
	    turnover?: number;
	    main_net?: number;
	    limit_up: boolean;
	    broken: boolean;
	    board_count?: number;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new BoardMember(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.pre_close = source["pre_close"];
	        this.change_pct = source["change_pct"];
	        this.amount = source["amount"];
	        this.turnover = source["turnover"];
	        this.main_net = source["main_net"];
	        this.limit_up = source["limit_up"];
	        this.broken = source["broken"];
	        this.board_count = source["board_count"];
	        this.reason = source["reason"];
	    }
	}
	export class Result {
	    current_state: any;
	    process: any;
	    evidence: any;
	    gaps: string[];
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current_state = source["current_state"];
	        this.process = source["process"];
	        this.evidence = source["evidence"];
	        this.gaps = source["gaps"];
	    }
	}
	export class Packet {
	    layer: string;
	    provider?: string;
	    projection: string;
	    params: Record<string, any>;
	    as_of?: string;
	    fetched_at?: string;
	    status: string;
	    issues?: contract.Issue[];
	    tried?: contract.Attempt[];
	    errors: Record<string, string>;
	    note?: string;
	    units?: Record<string, string>;
	    truncated?: boolean;
	    has_more?: boolean;
	    next_cursor?: string;
	    total_rows?: number;
	    returned_rows?: number;
	    data?: Result;
	
	    static createFrom(source: any = {}) {
	        return new Packet(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.layer = source["layer"];
	        this.provider = source["provider"];
	        this.projection = source["projection"];
	        this.params = source["params"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.status = source["status"];
	        this.issues = this.convertValues(source["issues"], contract.Issue);
	        this.tried = this.convertValues(source["tried"], contract.Attempt);
	        this.errors = source["errors"];
	        this.note = source["note"];
	        this.units = source["units"];
	        this.truncated = source["truncated"];
	        this.has_more = source["has_more"];
	        this.next_cursor = source["next_cursor"];
	        this.total_rows = source["total_rows"];
	        this.returned_rows = source["returned_rows"];
	        this.data = this.convertValues(source["data"], Result);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BoardDay {
	    date: string;
	    change_pct?: number;
	    amount?: number;
	    main_net?: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardDay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.change_pct = source["change_pct"];
	        this.amount = source["amount"];
	        this.main_net = source["main_net"];
	    }
	}
	export class BoardFlowPoint {
	    time: string;
	    main_net: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardFlowPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.main_net = source["main_net"];
	    }
	}
	export class BoardTrendPoint {
	    time: string;
	    pct?: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardTrendPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.pct = source["pct"];
	    }
	}
	export class BoardContextQuote {
	    price?: number;
	    change_pct?: number;
	    main_net?: number;
	    main_pct?: number;
	    up_count?: number;
	    down_count?: number;
	    amount?: number;
	    leader?: string;
	    leader_code?: string;
	    leader_pct?: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardContextQuote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.main_net = source["main_net"];
	        this.main_pct = source["main_pct"];
	        this.up_count = source["up_count"];
	        this.down_count = source["down_count"];
	        this.amount = source["amount"];
	        this.leader = source["leader"];
	        this.leader_code = source["leader_code"];
	        this.leader_pct = source["leader_pct"];
	    }
	}
	export class BoardContext {
	    code: string;
	    name: string;
	    kind: string;
	    trade_date: string;
	    phase: string;
	    as_of: string;
	    fetched_at: string;
	    provider?: string;
	    quote?: BoardContextQuote;
	    amount_avg20?: number;
	    amount_ratio?: number;
	    amount_note?: string;
	    trend_date?: string;
	    trend: BoardTrendPoint[];
	    flow: BoardFlowPoint[];
	    days: BoardDay[];
	    fund_flow_history?: Packet;
	    members: BoardMember[];
	    member_total: number;
	    member_status: string;
	    summary: BoardMemberSummary;
	    events: BoardEvent[];
	    errors?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new BoardContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.trade_date = source["trade_date"];
	        this.phase = source["phase"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.provider = source["provider"];
	        this.quote = this.convertValues(source["quote"], BoardContextQuote);
	        this.amount_avg20 = source["amount_avg20"];
	        this.amount_ratio = source["amount_ratio"];
	        this.amount_note = source["amount_note"];
	        this.trend_date = source["trend_date"];
	        this.trend = this.convertValues(source["trend"], BoardTrendPoint);
	        this.flow = this.convertValues(source["flow"], BoardFlowPoint);
	        this.days = this.convertValues(source["days"], BoardDay);
	        this.fund_flow_history = this.convertValues(source["fund_flow_history"], Packet);
	        this.members = this.convertValues(source["members"], BoardMember);
	        this.member_total = source["member_total"];
	        this.member_status = source["member_status"];
	        this.summary = this.convertValues(source["summary"], BoardMemberSummary);
	        this.events = this.convertValues(source["events"], BoardEvent);
	        this.errors = source["errors"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class BoardFlowLine {
	    code: string;
	    name: string;
	    last: number;
	    values: number[];
	    streak: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardFlowLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.last = source["last"];
	        this.values = source["values"];
	        this.streak = source["streak"];
	    }
	}
	export class BoardFlowLines {
	    kind: string;
	    date: string;
	    times: string[];
	    as_of: string;
	    inflow: BoardFlowLine[];
	    outflow: BoardFlowLine[];
	    total: number;
	    note?: string;
	    error?: string;
	    fetched_at: string;
	
	    static createFrom(source: any = {}) {
	        return new BoardFlowLines(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.date = source["date"];
	        this.times = source["times"];
	        this.as_of = source["as_of"];
	        this.inflow = this.convertValues(source["inflow"], BoardFlowLine);
	        this.outflow = this.convertValues(source["outflow"], BoardFlowLine);
	        this.total = source["total"];
	        this.note = source["note"];
	        this.error = source["error"];
	        this.fetched_at = source["fetched_at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class FuturesHistoryInput {
	    contract: string;
	    start_date: string;
	    end_date: string;
	    before?: string;
	    page_days?: number;
	
	    static createFrom(source: any = {}) {
	        return new FuturesHistoryInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.contract = source["contract"];
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	        this.before = source["before"];
	        this.page_days = source["page_days"];
	    }
	}
	export class HistoricalBarsInput {
	    code: string;
	    period: string;
	    start_date: string;
	    end_date: string;
	    time?: string;
	    before?: string;
	    page_days?: number;
	    online_fill?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HistoricalBarsInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.period = source["period"];
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	        this.time = source["time"];
	        this.before = source["before"];
	        this.page_days = source["page_days"];
	        this.online_fill = source["online_fill"];
	    }
	}
	export class HistoricalSnapshotInput {
	    window?: number;
	    comparison_mode?: string;
	    action?: string;
	    date?: string;
	    time?: string;
	    to_date?: string;
	    group?: string;
	    limit?: number;
	    cursor?: string;
	    codes?: string[];
	    transition?: string[];
	
	    static createFrom(source: any = {}) {
	        return new HistoricalSnapshotInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.window = source["window"];
	        this.comparison_mode = source["comparison_mode"];
	        this.action = source["action"];
	        this.date = source["date"];
	        this.time = source["time"];
	        this.to_date = source["to_date"];
	        this.group = source["group"];
	        this.limit = source["limit"];
	        this.cursor = source["cursor"];
	        this.codes = source["codes"];
	        this.transition = source["transition"];
	    }
	}
	export class LadderHistory {
	    days: market.LadderDay[];
	    summary?: market.LadderSummary;
	    fetched_at: string;
	    errors?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new LadderHistory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.days = this.convertValues(source["days"], market.LadderDay);
	        this.summary = this.convertValues(source["summary"], market.LadderSummary);
	        this.fetched_at = source["fetched_at"];
	        this.errors = source["errors"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PolicyNewsArchiveInput {
	    start_date: string;
	    end_date: string;
	    source?: string;
	    keyword?: string;
	    limit?: number;
	    cursor?: string;
	
	    static createFrom(source: any = {}) {
	        return new PolicyNewsArchiveInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start_date = source["start_date"];
	        this.end_date = source["end_date"];
	        this.source = source["source"];
	        this.keyword = source["keyword"];
	        this.limit = source["limit"];
	        this.cursor = source["cursor"];
	    }
	}
	export class ScreenField {
	    name: string;
	    kind: string;
	    unit: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.unit = source["unit"];
	    }
	}
	export class ScreenPreset {
	    name: string;
	    batch: number;
	    source: string;
	    rule: string;
	    depends: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenPreset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.batch = source["batch"];
	        this.source = source["source"];
	        this.rule = source["rule"];
	        this.depends = source["depends"];
	    }
	}
	export class PoolScreenPresets {
	    presets: ScreenPreset[];
	    fields: ScreenField[];
	    ops: string[];
	    theme_split: string[];
	    theme_fallback: string;
	
	    static createFrom(source: any = {}) {
	        return new PoolScreenPresets(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.presets = this.convertValues(source["presets"], ScreenPreset);
	        this.fields = this.convertValues(source["fields"], ScreenField);
	        this.ops = source["ops"];
	        this.theme_split = source["theme_split"];
	        this.theme_fallback = source["theme_fallback"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PrevMetric {
	    id: string;
	    compare_mode: string;
	    value?: number;
	    value_reason?: string;
	    prev_value?: number;
	    prev_date: string;
	    prev_as_of?: string;
	    prev_at?: string;
	    prev_status: string;
	    prev_reason?: string;
	    delta?: number;
	    delta_pct?: number;
	    position?: market.MetricPosition;
	
	    static createFrom(source: any = {}) {
	        return new PrevMetric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.compare_mode = source["compare_mode"];
	        this.value = source["value"];
	        this.value_reason = source["value_reason"];
	        this.prev_value = source["prev_value"];
	        this.prev_date = source["prev_date"];
	        this.prev_as_of = source["prev_as_of"];
	        this.prev_at = source["prev_at"];
	        this.prev_status = source["prev_status"];
	        this.prev_reason = source["prev_reason"];
	        this.delta = source["delta"];
	        this.delta_pct = source["delta_pct"];
	        this.position = this.convertValues(source["position"], market.MetricPosition);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PrevMetricPacket {
	    as_of: string;
	    trade_date: string;
	    prev_date: string;
	    phase: string;
	    metrics: PrevMetric[];
	    units: Record<string, string>;
	    errors?: Record<string, string>;
	    retry_error?: string;
	
	    static createFrom(source: any = {}) {
	        return new PrevMetricPacket(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.as_of = source["as_of"];
	        this.trade_date = source["trade_date"];
	        this.prev_date = source["prev_date"];
	        this.phase = source["phase"];
	        this.metrics = this.convertValues(source["metrics"], PrevMetric);
	        this.units = source["units"];
	        this.errors = source["errors"];
	        this.retry_error = source["retry_error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ReviewContext {
	    kind: string;
	    date: string;
	    evidenceDate: string;
	    asOf?: string;
	    digest: string;
	    packets: Record<string, Array<number>>;
	    notes: string[];
	
	    static createFrom(source: any = {}) {
	        return new ReviewContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.date = source["date"];
	        this.evidenceDate = source["evidenceDate"];
	        this.asOf = source["asOf"];
	        this.digest = source["digest"];
	        this.packets = source["packets"];
	        this.notes = source["notes"];
	    }
	}
	
	export class ScreenFilter {
	    field: string;
	    op: string;
	    value: any;
	
	    static createFrom(source: any = {}) {
	        return new ScreenFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.op = source["op"];
	        this.value = source["value"];
	    }
	}
	export class ScreenInput {
	    date: string;
	    layer?: string;
	    provider?: string;
	    fetched_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.layer = source["layer"];
	        this.provider = source["provider"];
	        this.fetched_at = source["fetched_at"];
	    }
	}
	
	export class ScreenQuery {
	    preset: string;
	    pool: string;
	    filters: ScreenFilter[];
	    date: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preset = source["preset"];
	        this.pool = source["pool"];
	        this.filters = this.convertValues(source["filters"], ScreenFilter);
	        this.date = source["date"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenRow {
	    code: string;
	    name: string;
	    price?: number;
	    change_pct?: number;
	    amount?: number;
	    float_mv?: number;
	    turnover?: number;
	    board_count?: number;
	    prev_board?: number;
	    days?: number;
	    boards?: number;
	    first_seal?: string;
	    last_seal?: string;
	    seal_fund?: number;
	    seal_breaks?: number;
	    limit_price?: number;
	    amplitude?: number;
	    industry?: string;
	    reason?: string;
	    board_type?: string;
	    suc_rate?: number;
	    why?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ScreenRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.amount = source["amount"];
	        this.float_mv = source["float_mv"];
	        this.turnover = source["turnover"];
	        this.board_count = source["board_count"];
	        this.prev_board = source["prev_board"];
	        this.days = source["days"];
	        this.boards = source["boards"];
	        this.first_seal = source["first_seal"];
	        this.last_seal = source["last_seal"];
	        this.seal_fund = source["seal_fund"];
	        this.seal_breaks = source["seal_breaks"];
	        this.limit_price = source["limit_price"];
	        this.amplitude = source["amplitude"];
	        this.industry = source["industry"];
	        this.reason = source["reason"];
	        this.board_type = source["board_type"];
	        this.suc_rate = source["suc_rate"];
	        this.why = source["why"];
	    }
	}
	export class ScreenResult {
	    name: string;
	    date: string;
	    as_of: string;
	    status: string;
	    rows: ScreenRow[];
	    total: number;
	    filters: string;
	    fetched_at: string;
	    layer?: string;
	    provider?: string;
	    inputs?: ScreenInput[];
	    reason?: string;
	    errors?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new ScreenResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.date = source["date"];
	        this.as_of = source["as_of"];
	        this.status = source["status"];
	        this.rows = this.convertValues(source["rows"], ScreenRow);
	        this.total = source["total"];
	        this.filters = source["filters"];
	        this.fetched_at = source["fetched_at"];
	        this.layer = source["layer"];
	        this.provider = source["provider"];
	        this.inputs = this.convertValues(source["inputs"], ScreenInput);
	        this.reason = source["reason"];
	        this.errors = source["errors"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace chat {
	
	export class AgentMCPServer {
	    name: string;
	    transport: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentMCPServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.transport = source["transport"];
	    }
	}
	export class AgentInstruction {
	    path: string;
	    exists: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AgentInstruction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.exists = source["exists"];
	    }
	}
	export class AgentCapability {
	    name: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentCapability(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	    }
	}
	export class AgentCapabilities {
	    configPath: string;
	    skillsDir: string;
	    baseInstruction: string;
	    skills: AgentCapability[];
	    instructions: AgentInstruction[];
	    mcpServers: AgentMCPServer[];
	    builtinTools: AgentCapability[];
	    enableShell: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentCapabilities(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configPath = source["configPath"];
	        this.skillsDir = source["skillsDir"];
	        this.baseInstruction = source["baseInstruction"];
	        this.skills = this.convertValues(source["skills"], AgentCapability);
	        this.instructions = this.convertValues(source["instructions"], AgentInstruction);
	        this.mcpServers = this.convertValues(source["mcpServers"], AgentMCPServer);
	        this.builtinTools = this.convertValues(source["builtinTools"], AgentCapability);
	        this.enableShell = source["enableShell"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class AgentMCPInspection {
	    tools: AgentCapability[];
	    // Go type: time
	    checkedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new AgentMCPInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tools = this.convertValues(source["tools"], AgentCapability);
	        this.checkedAt = this.convertValues(source["checkedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class UnresolvedDraftItem {
	    text: string;
	    reason: string;
	    suggestedFeature?: string;
	    suggestedFieldId?: string;
	    suggestedBlockId?: string;
	
	    static createFrom(source: any = {}) {
	        return new UnresolvedDraftItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.reason = source["reason"];
	        this.suggestedFeature = source["suggestedFeature"];
	        this.suggestedFieldId = source["suggestedFieldId"];
	        this.suggestedBlockId = source["suggestedBlockId"];
	    }
	}
	export class ScreenDraftProposal {
	    mode: string;
	    model?: string;
	    explanation?: string;
	    spec: screener.ScreenSpec;
	    validation: screener.ScreenSpecDraftValidation;
	    unresolved?: UnresolvedDraftItem[];
	    warnings?: string[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenDraftProposal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.model = source["model"];
	        this.explanation = source["explanation"];
	        this.spec = this.convertValues(source["spec"], screener.ScreenSpec);
	        this.validation = this.convertValues(source["validation"], screener.ScreenSpecDraftValidation);
	        this.unresolved = this.convertValues(source["unresolved"], UnresolvedDraftItem);
	        this.warnings = source["warnings"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ToolResult {
	    name: string;
	    args: string;
	    result: string;
	    resultRef: string;
	
	    static createFrom(source: any = {}) {
	        return new ToolResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.args = source["args"];
	        this.result = source["result"];
	        this.resultRef = source["resultRef"];
	    }
	}
	export class Turn {
	    role: string;
	    content: string;
	    toolResults?: ToolResult[];
	    messages?: schema.Message[];
	
	    static createFrom(source: any = {}) {
	        return new Turn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	        this.toolResults = this.convertValues(source["toolResults"], ToolResult);
	        this.messages = this.convertValues(source["messages"], schema.Message);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace contract {
	
	export class Attempt {
	    provider: string;
	    outcome: string;
	    detail?: string;
	    ms: number;
	
	    static createFrom(source: any = {}) {
	        return new Attempt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.outcome = source["outcome"];
	        this.detail = source["detail"];
	        this.ms = source["ms"];
	    }
	}
	export class Issue {
	    code: string;
	    severity: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.severity = source["severity"];
	        this.detail = source["detail"];
	    }
	}

}

export namespace data {
	
	export class AIConfig {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    name: string;
	    baseUrl: string;
	    apiKey: string;
	    modelName: string;
	    modelType: string;
	    maxTokens: number;
	    contextWindow: number;
	    temperature: number;
	    timeOut: number;
	    httpProxy: string;
	    httpProxyEnabled: boolean;
	    sessionId: string;
	    thinking: boolean;
	    supportVision: boolean;
	    extraHeaders: string;
	
	    static createFrom(source: any = {}) {
	        return new AIConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKey = source["apiKey"];
	        this.modelName = source["modelName"];
	        this.modelType = source["modelType"];
	        this.maxTokens = source["maxTokens"];
	        this.contextWindow = source["contextWindow"];
	        this.temperature = source["temperature"];
	        this.timeOut = source["timeOut"];
	        this.httpProxy = source["httpProxy"];
	        this.httpProxyEnabled = source["httpProxyEnabled"];
	        this.sessionId = source["sessionId"];
	        this.thinking = source["thinking"];
	        this.supportVision = source["supportVision"];
	        this.extraHeaders = source["extraHeaders"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AiConfigInput {
	    id: number;
	    name: string;
	    baseUrl: string;
	    apiKey: string;
	    modelName: string;
	    temperature: number;
	    maxTokens: number;
	    timeOut: number;
	    thinking: boolean;
	    contextWindow?: number;
	
	    static createFrom(source: any = {}) {
	        return new AiConfigInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKey = source["apiKey"];
	        this.modelName = source["modelName"];
	        this.temperature = source["temperature"];
	        this.maxTokens = source["maxTokens"];
	        this.timeOut = source["timeOut"];
	        this.thinking = source["thinking"];
	        this.contextWindow = source["contextWindow"];
	    }
	}
	export class AiConfigTest {
	    ok: boolean;
	    models: string[];
	    error: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new AiConfigTest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.models = source["models"];
	        this.error = source["error"];
	        this.note = source["note"];
	    }
	}
	export class AiConfigView {
	    id: number;
	    name: string;
	    baseUrl: string;
	    modelName: string;
	    apiKeyMask: string;
	    hasKey: boolean;
	    temperature: number;
	    maxTokens: number;
	    timeOut: number;
	    thinking: boolean;
	    contextWindow: number;
	
	    static createFrom(source: any = {}) {
	        return new AiConfigView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.modelName = source["modelName"];
	        this.apiKeyMask = source["apiKeyMask"];
	        this.hasKey = source["hasKey"];
	        this.temperature = source["temperature"];
	        this.maxTokens = source["maxTokens"];
	        this.timeOut = source["timeOut"];
	        this.thinking = source["thinking"];
	        this.contextWindow = source["contextWindow"];
	    }
	}
	export class BatchWatchlistFailure {
	    code: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new BatchWatchlistFailure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.reason = source["reason"];
	    }
	}
	export class BatchWatchlistItem {
	    code: string;
	    name?: string;
	    price?: number;
	
	    static createFrom(source: any = {}) {
	        return new BatchWatchlistItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	    }
	}
	export class BatchWatchlistRequest {
	    codes?: string[];
	    items?: BatchWatchlistItem[];
	    groupId?: number;
	    createGroupName?: string;
	
	    static createFrom(source: any = {}) {
	        return new BatchWatchlistRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.codes = source["codes"];
	        this.items = this.convertValues(source["items"], BatchWatchlistItem);
	        this.groupId = source["groupId"];
	        this.createGroupName = source["createGroupName"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BatchWatchlistResult {
	    ok: boolean;
	    groupId: number;
	    groupName?: string;
	    createdGroup?: boolean;
	    newlyFollowed: string[];
	    addedToGroupOnly: string[];
	    alreadyInGroup: string[];
	    failed: BatchWatchlistFailure[];
	    totalInput: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new BatchWatchlistResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.groupId = source["groupId"];
	        this.groupName = source["groupName"];
	        this.createdGroup = source["createdGroup"];
	        this.newlyFollowed = source["newlyFollowed"];
	        this.addedToGroupOnly = source["addedToGroupOnly"];
	        this.alreadyInGroup = source["alreadyInGroup"];
	        this.failed = this.convertValues(source["failed"], BatchWatchlistFailure);
	        this.totalInput = source["totalInput"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BatchWatchlistUndoRequest {
	    groupId: number;
	    createdGroup?: boolean;
	    newlyFollowed?: string[];
	    addedToGroupOnly?: string[];
	
	    static createFrom(source: any = {}) {
	        return new BatchWatchlistUndoRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.groupId = source["groupId"];
	        this.createdGroup = source["createdGroup"];
	        this.newlyFollowed = source["newlyFollowed"];
	        this.addedToGroupOnly = source["addedToGroupOnly"];
	    }
	}
	export class BoardTaxonomyNode {
	    code: string;
	    name: string;
	    rank: number;
	    parent?: string;
	    stock_count?: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardTaxonomyNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.rank = source["rank"];
	        this.parent = source["parent"];
	        this.stock_count = source["stock_count"];
	    }
	}
	export class BoardTaxonomyResult {
	    known: boolean;
	    code: string;
	    node?: BoardTaxonomyNode;
	    children: BoardTaxonomyNode[];
	    error?: string;
	    built_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new BoardTaxonomyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.known = source["known"];
	        this.code = source["code"];
	        this.node = this.convertValues(source["node"], BoardTaxonomyNode);
	        this.children = this.convertValues(source["children"], BoardTaxonomyNode);
	        this.error = source["error"];
	        this.built_at = source["built_at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomIndicatorDraftResult {
	    spec: screener.CustomIndicatorSpec;
	    validation: screener.CustomIndicatorValidation;
	    parseErrors?: string[];
	    parseWarnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorDraftResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.spec = this.convertValues(source["spec"], screener.CustomIndicatorSpec);
	        this.validation = this.convertValues(source["validation"], screener.CustomIndicatorValidation);
	        this.parseErrors = source["parseErrors"];
	        this.parseWarnings = source["parseWarnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DynamicBoardSummary {
	    id: string;
	    name: string;
	    description?: string;
	    matchedCount: number;
	    evaluableCount?: number;
	    unknownCount?: number;
	    dataStatus?: string;
	    targetDate?: string;
	    quoteDate?: string;
	    pendingSettlement?: boolean;
	    stale?: boolean;
	    archiveDays?: number;
	    archiveMissing?: number;
	    avgChangePct?: number;
	    upCount: number;
	    downCount: number;
	    limitUpCount: number;
	    totalAmount: number;
	    leaderCode?: string;
	    leaderName?: string;
	    leaderChangePct?: number;
	    ruleCount: number;
	    builtIn?: boolean;
	    asOf?: string;
	    provider?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.matchedCount = source["matchedCount"];
	        this.evaluableCount = source["evaluableCount"];
	        this.unknownCount = source["unknownCount"];
	        this.dataStatus = source["dataStatus"];
	        this.targetDate = source["targetDate"];
	        this.quoteDate = source["quoteDate"];
	        this.pendingSettlement = source["pendingSettlement"];
	        this.stale = source["stale"];
	        this.archiveDays = source["archiveDays"];
	        this.archiveMissing = source["archiveMissing"];
	        this.avgChangePct = source["avgChangePct"];
	        this.upCount = source["upCount"];
	        this.downCount = source["downCount"];
	        this.limitUpCount = source["limitUpCount"];
	        this.totalAmount = source["totalAmount"];
	        this.leaderCode = source["leaderCode"];
	        this.leaderName = source["leaderName"];
	        this.leaderChangePct = source["leaderChangePct"];
	        this.ruleCount = source["ruleCount"];
	        this.builtIn = source["builtIn"];
	        this.asOf = source["asOf"];
	        this.provider = source["provider"];
	        this.error = source["error"];
	    }
	}
	export class DynamicBoardTickBoardReport {
	    boardId: string;
	    boardName: string;
	    dataStatus: string;
	    confirmedCount: number;
	    enterCount: number;
	    exitCount: number;
	    unknownCount?: number;
	    applied: boolean;
	    settled?: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardTickBoardReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.boardId = source["boardId"];
	        this.boardName = source["boardName"];
	        this.dataStatus = source["dataStatus"];
	        this.confirmedCount = source["confirmedCount"];
	        this.enterCount = source["enterCount"];
	        this.exitCount = source["exitCount"];
	        this.unknownCount = source["unknownCount"];
	        this.applied = source["applied"];
	        this.settled = source["settled"];
	        this.error = source["error"];
	    }
	}
	export class DynamicBoardTickReport {
	    at: string;
	    targetDate: string;
	    phase: string;
	    settled?: boolean;
	    skipped?: boolean;
	    skipReason?: string;
	    boards?: DynamicBoardTickBoardReport[];
	    events?: screener.DynamicBoardEvent[];
	    summaries?: DynamicBoardSummary[];
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardTickReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = source["at"];
	        this.targetDate = source["targetDate"];
	        this.phase = source["phase"];
	        this.settled = source["settled"];
	        this.skipped = source["skipped"];
	        this.skipReason = source["skipReason"];
	        this.boards = this.convertValues(source["boards"], DynamicBoardTickBoardReport);
	        this.events = this.convertValues(source["events"], screener.DynamicBoardEvent);
	        this.summaries = this.convertValues(source["summaries"], DynamicBoardSummary);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KLineData {
	    day: string;
	    open: string;
	    close: string;
	    high: string;
	    low: string;
	    volume: string;
	    volumeUnit?: string;
	    volumeAdjusted?: boolean;
	    amount: string;
	    avgPrice?: string;
	    avgPriceEstimated?: boolean;
	    rawOpen?: string;
	    rawHigh?: string;
	    rawLow?: string;
	    rawClose?: string;
	    preClose?: string;
	    changePercent: string;
	    changeValue: string;
	    amplitude: string;
	    turnoverRate: string;
	    turnoverSource?: string;
	    volumeRatio: string;
	    ma?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new KLineData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.day = source["day"];
	        this.open = source["open"];
	        this.close = source["close"];
	        this.high = source["high"];
	        this.low = source["low"];
	        this.volume = source["volume"];
	        this.volumeUnit = source["volumeUnit"];
	        this.volumeAdjusted = source["volumeAdjusted"];
	        this.amount = source["amount"];
	        this.avgPrice = source["avgPrice"];
	        this.avgPriceEstimated = source["avgPriceEstimated"];
	        this.rawOpen = source["rawOpen"];
	        this.rawHigh = source["rawHigh"];
	        this.rawLow = source["rawLow"];
	        this.rawClose = source["rawClose"];
	        this.preClose = source["preClose"];
	        this.changePercent = source["changePercent"];
	        this.changeValue = source["changeValue"];
	        this.amplitude = source["amplitude"];
	        this.turnoverRate = source["turnoverRate"];
	        this.turnoverSource = source["turnoverSource"];
	        this.volumeRatio = source["volumeRatio"];
	        this.ma = source["ma"];
	    }
	}
	export class EvalCustomIndicatorsRequest {
	    code: string;
	    bars?: KLineData[];
	    indicatorIds?: string[];
	    drafts?: screener.CustomIndicatorSpec[];
	    source?: string;
	    adjust?: string;
	
	    static createFrom(source: any = {}) {
	        return new EvalCustomIndicatorsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.bars = this.convertValues(source["bars"], KLineData);
	        this.indicatorIds = source["indicatorIds"];
	        this.drafts = this.convertValues(source["drafts"], screener.CustomIndicatorSpec);
	        this.source = source["source"];
	        this.adjust = source["adjust"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FollowedFund {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    code: string;
	    name: string;
	    netUnitValue?: number;
	    netUnitValueDate: string;
	    netEstimatedUnit?: number;
	    netEstimatedUnitTime: string;
	    netAccumulated?: number;
	    netEstimatedRate?: number;
	    netUnitValuePrev?: number;
	    netActualRate?: number;
	    fundBasic: securitycatalog.FundBasic;
	
	    static createFrom(source: any = {}) {
	        return new FollowedFund(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.netUnitValue = source["netUnitValue"];
	        this.netUnitValueDate = source["netUnitValueDate"];
	        this.netEstimatedUnit = source["netEstimatedUnit"];
	        this.netEstimatedUnitTime = source["netEstimatedUnitTime"];
	        this.netAccumulated = source["netAccumulated"];
	        this.netEstimatedRate = source["netEstimatedRate"];
	        this.netUnitValuePrev = source["netUnitValuePrev"];
	        this.netActualRate = source["netActualRate"];
	        this.fundBasic = this.convertValues(source["fundBasic"], securitycatalog.FundBasic);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FollowedFundPagedResult {
	    items: FollowedFund[];
	    totalCount: number;
	    pageIndex: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new FollowedFundPagedResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], FollowedFund);
	        this.totalCount = source["totalCount"];
	        this.pageIndex = source["pageIndex"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Group {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    name: string;
	    sort: number;
	
	    static createFrom(source: any = {}) {
	        return new Group(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.name = source["name"];
	        this.sort = source["sort"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class GroupStock {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    stockCode: string;
	    groupId: number;
	    groupInfo: Group;
	
	    static createFrom(source: any = {}) {
	        return new GroupStock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.stockCode = source["stockCode"];
	        this.groupId = source["groupId"];
	        this.groupInfo = this.convertValues(source["groupInfo"], Group);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FollowedStock {
	    StockCode: string;
	    Name: string;
	    Volume: number;
	    CostPrice: number;
	    Price: number;
	    PriceChange: number;
	    ChangePercent: number;
	    AlarmChangePercent: number;
	    AlarmPrice: number;
	    // Go type: time
	    Time: any;
	    Sort: number;
	    Cron?: string;
	    IsDel: number;
	    Groups: GroupStock[];
	    AiConfigId: number;
	    EntryPrice: number;
	    TakeProfitPrice: number;
	    StopLossPrice: number;
	
	    static createFrom(source: any = {}) {
	        return new FollowedStock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.StockCode = source["StockCode"];
	        this.Name = source["Name"];
	        this.Volume = source["Volume"];
	        this.CostPrice = source["CostPrice"];
	        this.Price = source["Price"];
	        this.PriceChange = source["PriceChange"];
	        this.ChangePercent = source["ChangePercent"];
	        this.AlarmChangePercent = source["AlarmChangePercent"];
	        this.AlarmPrice = source["AlarmPrice"];
	        this.Time = this.convertValues(source["Time"], null);
	        this.Sort = source["Sort"];
	        this.Cron = source["Cron"];
	        this.IsDel = source["IsDel"];
	        this.Groups = this.convertValues(source["Groups"], GroupStock);
	        this.AiConfigId = source["AiConfigId"];
	        this.EntryPrice = source["EntryPrice"];
	        this.TakeProfitPrice = source["TakeProfitPrice"];
	        this.StopLossPrice = source["StopLossPrice"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FundHistoryNetValue {
	    date: string;
	    netValue: number;
	    accumValue: number;
	    dailyGrowth: number;
	    buyStatus: string;
	    sellStatus: string;
	
	    static createFrom(source: any = {}) {
	        return new FundHistoryNetValue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.netValue = source["netValue"];
	        this.accumValue = source["accumValue"];
	        this.dailyGrowth = source["dailyGrowth"];
	        this.buyStatus = source["buyStatus"];
	        this.sellStatus = source["sellStatus"];
	    }
	}
	export class FundHoldingStock {
	    rank: number;
	    stockCode: string;
	    stockName: string;
	    ratio: number;
	    shares: string;
	    marketCap: string;
	    quarter: string;
	    price?: number;
	    changeRate?: number;
	    market: string;
	
	    static createFrom(source: any = {}) {
	        return new FundHoldingStock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rank = source["rank"];
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.ratio = source["ratio"];
	        this.shares = source["shares"];
	        this.marketCap = source["marketCap"];
	        this.quarter = source["quarter"];
	        this.price = source["price"];
	        this.changeRate = source["changeRate"];
	        this.market = source["market"];
	    }
	}
	export class FundRankingItem {
	    code: string;
	    name: string;
	    pinyin: string;
	    netValueDate: string;
	    netUnitValue?: number;
	    netAccumulated?: number;
	    dailyGrowth?: number;
	    weekGrowth?: number;
	    monthGrowth?: number;
	    threeMonthGrowth?: number;
	    sixMonthGrowth?: number;
	    yearGrowth?: number;
	    twoYearGrowth?: number;
	    threeYearGrowth?: number;
	    ytdGrowth?: number;
	    sinceInception?: number;
	    establishDate: string;
	    purchasable: boolean;
	    scale?: number;
	    purchaseRate?: number;
	    discountRate?: number;
	    fundTypeDetail: string;
	
	    static createFrom(source: any = {}) {
	        return new FundRankingItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.pinyin = source["pinyin"];
	        this.netValueDate = source["netValueDate"];
	        this.netUnitValue = source["netUnitValue"];
	        this.netAccumulated = source["netAccumulated"];
	        this.dailyGrowth = source["dailyGrowth"];
	        this.weekGrowth = source["weekGrowth"];
	        this.monthGrowth = source["monthGrowth"];
	        this.threeMonthGrowth = source["threeMonthGrowth"];
	        this.sixMonthGrowth = source["sixMonthGrowth"];
	        this.yearGrowth = source["yearGrowth"];
	        this.twoYearGrowth = source["twoYearGrowth"];
	        this.threeYearGrowth = source["threeYearGrowth"];
	        this.ytdGrowth = source["ytdGrowth"];
	        this.sinceInception = source["sinceInception"];
	        this.establishDate = source["establishDate"];
	        this.purchasable = source["purchasable"];
	        this.scale = source["scale"];
	        this.purchaseRate = source["purchaseRate"];
	        this.discountRate = source["discountRate"];
	        this.fundTypeDetail = source["fundTypeDetail"];
	    }
	}
	export class FundRankingResult {
	    items: FundRankingItem[];
	    totalCount: number;
	    pageIndex: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new FundRankingResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], FundRankingItem);
	        this.totalCount = source["totalCount"];
	        this.pageIndex = source["pageIndex"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FundSearchItem {
	    code: string;
	    name: string;
	    type: string;
	
	    static createFrom(source: any = {}) {
	        return new FundSearchItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.type = source["type"];
	    }
	}
	export class GlobalIndexTrendItem {
	    time: string;
	    price: number;
	    avgPrice: number;
	    volume: number;
	    amount: number;
	
	    static createFrom(source: any = {}) {
	        return new GlobalIndexTrendItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.price = source["price"];
	        this.avgPrice = source["avgPrice"];
	        this.volume = source["volume"];
	        this.amount = source["amount"];
	    }
	}
	export class GlobalIndexTrendResult {
	    code: string;
	    name: string;
	    preClose: number;
	    date: string;
	    items: GlobalIndexTrendItem[];
	
	    static createFrom(source: any = {}) {
	        return new GlobalIndexTrendResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.preClose = source["preClose"];
	        this.date = source["date"];
	        this.items = this.convertValues(source["items"], GlobalIndexTrendItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class IntradayPulseRow {
	    time: string;
	    up?: number;
	    down?: number;
	    flat?: number;
	    median?: number;
	    amount_total?: number;
	    sh_index_pct?: number;
	    zt?: number;
	    zb?: number;
	    dt?: number;
	    seal_rate?: number;
	    max_board?: number;
	    y_rate?: number;
	    bins?: number[];
	
	    static createFrom(source: any = {}) {
	        return new IntradayPulseRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.up = source["up"];
	        this.down = source["down"];
	        this.flat = source["flat"];
	        this.median = source["median"];
	        this.amount_total = source["amount_total"];
	        this.sh_index_pct = source["sh_index_pct"];
	        this.zt = source["zt"];
	        this.zb = source["zb"];
	        this.dt = source["dt"];
	        this.seal_rate = source["seal_rate"];
	        this.max_board = source["max_board"];
	        this.y_rate = source["y_rate"];
	        this.bins = source["bins"];
	    }
	}
	export class IntradayPulse {
	    trade_date: string;
	    prev_date: string;
	    phase: string;
	    today: IntradayPulseRow[];
	    prev: IntradayPulseRow[];
	    fetched_at: string;
	    today_note?: string;
	    prev_note?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new IntradayPulse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.trade_date = source["trade_date"];
	        this.prev_date = source["prev_date"];
	        this.phase = source["phase"];
	        this.today = this.convertValues(source["today"], IntradayPulseRow);
	        this.prev = this.convertValues(source["prev"], IntradayPulseRow);
	        this.fetched_at = source["fetched_at"];
	        this.today_note = source["today_note"];
	        this.prev_note = source["prev_note"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class JudgmentCandidateView {
	    candidateId: string;
	    sessionId?: string;
	    target: string;
	    targetName?: string;
	    thesis: string;
	    invalidation: string;
	    propositionKind: string;
	    proposition: string;
	    threshold: number;
	    p: number;
	    asOf: string;
	    settleDate: string;
	    evidenceRefs?: string[];
	    status: string;
	    frozenRecordId?: string;
	
	    static createFrom(source: any = {}) {
	        return new JudgmentCandidateView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.candidateId = source["candidateId"];
	        this.sessionId = source["sessionId"];
	        this.target = source["target"];
	        this.targetName = source["targetName"];
	        this.thesis = source["thesis"];
	        this.invalidation = source["invalidation"];
	        this.propositionKind = source["propositionKind"];
	        this.proposition = source["proposition"];
	        this.threshold = source["threshold"];
	        this.p = source["p"];
	        this.asOf = source["asOf"];
	        this.settleDate = source["settleDate"];
	        this.evidenceRefs = source["evidenceRefs"];
	        this.status = source["status"];
	        this.frozenRecordId = source["frozenRecordId"];
	    }
	}
	export class JudgmentEdit {
	    candidateId: string;
	    target: string;
	    targetName: string;
	    thesis: string;
	    invalidation: string;
	    propositionKind: string;
	    proposition: string;
	    threshold: number;
	    p: number;
	    evidenceRefs: string[];
	
	    static createFrom(source: any = {}) {
	        return new JudgmentEdit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.candidateId = source["candidateId"];
	        this.target = source["target"];
	        this.targetName = source["targetName"];
	        this.thesis = source["thesis"];
	        this.invalidation = source["invalidation"];
	        this.propositionKind = source["propositionKind"];
	        this.proposition = source["proposition"];
	        this.threshold = source["threshold"];
	        this.p = source["p"];
	        this.evidenceRefs = source["evidenceRefs"];
	    }
	}
	export class JudgmentResult {
	    record: models.JudgmentRecord;
	    settlement: models.JudgmentSettlement;
	
	    static createFrom(source: any = {}) {
	        return new JudgmentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.record = this.convertValues(source["record"], models.JudgmentRecord);
	        this.settlement = this.convertValues(source["settlement"], models.JudgmentSettlement);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class JudgmentReviewView {
	    date: string;
	    results: JudgmentResult[];
	    total: number;
	    hit: number;
	    miss: number;
	    pending: number;
	    unresolvable: number;
	    meanBrier?: number;
	
	    static createFrom(source: any = {}) {
	        return new JudgmentReviewView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.results = this.convertValues(source["results"], JudgmentResult);
	        this.total = source["total"];
	        this.hit = source["hit"];
	        this.miss = source["miss"];
	        this.pending = source["pending"];
	        this.unresolvable = source["unresolvable"];
	        this.meanBrier = source["meanBrier"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class KLineSourceResult {
	    data?: KLineData[];
	    name?: string;
	    source: string;
	    adjustment?: string;
	    status?: string;
	    issues?: contract.Issue[];
	    note?: string;
	    cached?: boolean;
	    stale?: boolean;
	    provisional?: boolean;
	    fetchedAt?: string;
	    historyExhausted?: boolean;
	    originalQfq?: boolean;
	    providerQfq?: boolean;
	    providerQfqSince?: string;
	    providerQfqThrough?: string;
	    sourceIndicators?: screener.SourceIndicatorRow[];
	
	    static createFrom(source: any = {}) {
	        return new KLineSourceResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.data = this.convertValues(source["data"], KLineData);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.adjustment = source["adjustment"];
	        this.status = source["status"];
	        this.issues = this.convertValues(source["issues"], contract.Issue);
	        this.note = source["note"];
	        this.cached = source["cached"];
	        this.stale = source["stale"];
	        this.provisional = source["provisional"];
	        this.fetchedAt = source["fetchedAt"];
	        this.historyExhausted = source["historyExhausted"];
	        this.originalQfq = source["originalQfq"];
	        this.providerQfq = source["providerQfq"];
	        this.providerQfqSince = source["providerQfqSince"];
	        this.providerQfqThrough = source["providerQfqThrough"];
	        this.sourceIndicators = this.convertValues(source["sourceIndicators"], screener.SourceIndicatorRow);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MarketEmotion {
	    market_degree: string;
	    shsz_balance: string;
	    shsz_balance_change_px: string;
	    up_ratio: string;
	    up_ratio_num: string;
	    performance: string;
	    up_open_ratio: string;
	    profit_ratio: string;
	    // Go type: struct { SuspendNum int "json:\"suspend_num\""; UpNum int "json:\"up_num\""; DownNum int "json:\"down_num\""; RiseNum int "json:\"rise_num\""; FallNum int "json:\"fall_num\""; FlatNum int "json:\"flat_num\"" }
	    up_down_dis: any;
	    // Go type: struct { Row1 []string "json:\"row1\""; Row2 []string "json:\"row2\""; Row3 []string "json:\"row3\"" }
	    limit_up_board: any;
	
	    static createFrom(source: any = {}) {
	        return new MarketEmotion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.market_degree = source["market_degree"];
	        this.shsz_balance = source["shsz_balance"];
	        this.shsz_balance_change_px = source["shsz_balance_change_px"];
	        this.up_ratio = source["up_ratio"];
	        this.up_ratio_num = source["up_ratio_num"];
	        this.performance = source["performance"];
	        this.up_open_ratio = source["up_open_ratio"];
	        this.profit_ratio = source["profit_ratio"];
	        this.up_down_dis = this.convertValues(source["up_down_dis"], Object);
	        this.limit_up_board = this.convertValues(source["limit_up_board"], Object);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MarketProviderKeyStatus {
	    provider: string;
	    displayName: string;
	    envVar: string;
	    configured: boolean;
	    source: string;
	    masked: string;
	    hasLocal: boolean;
	    hasEnv: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MarketProviderKeyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.displayName = source["displayName"];
	        this.envVar = source["envVar"];
	        this.configured = source["configured"];
	        this.source = source["source"];
	        this.masked = source["masked"];
	        this.hasLocal = source["hasLocal"];
	        this.hasEnv = source["hasEnv"];
	    }
	}
	export class MarketProviderKeySaveResult {
	    ok: boolean;
	    reason?: string;
	    message: string;
	    status: MarketProviderKeyStatus;
	
	    static createFrom(source: any = {}) {
	        return new MarketProviderKeySaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.reason = source["reason"];
	        this.message = source["message"];
	        this.status = this.convertValues(source["status"], MarketProviderKeyStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class OnlineMetrics {
	    code: string;
	    turnover_rate?: number;
	    total_mv?: number;
	    float_mv?: number;
	    pe_ttm?: number;
	    pb?: number;
	    list_date?: string;
	    list_days?: number;
	    is_st?: boolean;
	    board?: string;
	    avg_price?: number;
	    total_shares?: number;
	    float_shares?: number;
	    concept?: string;
	    industry?: string;
	    main_net?: number;
	    main_net_pct?: number;
	    big_net?: number;
	    main_net_ratio?: number;
	    main_3?: number;
	    main_5?: number;
	    main_10?: number;
	    small_net?: number;
	    zt_yesterday?: boolean;
	    board_count?: number;
	    prev_board?: number;
	    seal_fund?: number;
	    seal_ratio?: number;
	    seal_float_ratio?: number;
	    seal_first?: string;
	    seal_last?: string;
	    seal_breaks?: number;
	    yizi?: boolean;
	    board_type?: string;
	    limit_reason?: string;
	    damian?: boolean;
	    zt_20?: number;
	    zb_20?: number;
	    lhb_20?: number;
	    lhb_last?: string;
	    lhb_net?: number;
	    pct_5?: number;
	    pct_10?: number;
	    pct_20?: number;
	    max_20?: number;
	    amp_5?: number;
	    dist_20h?: number;
	    dist_60h?: number;
	    ma_trend?: string;
	    vol_ratio_5?: number;
	    turnover_5?: number;
	    vol_20?: number;
	    up_days?: number;
	    down_days?: number;
	    daily_as_of?: string;
	    flow_as_of?: string;
	
	    static createFrom(source: any = {}) {
	        return new OnlineMetrics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.turnover_rate = source["turnover_rate"];
	        this.total_mv = source["total_mv"];
	        this.float_mv = source["float_mv"];
	        this.pe_ttm = source["pe_ttm"];
	        this.pb = source["pb"];
	        this.list_date = source["list_date"];
	        this.list_days = source["list_days"];
	        this.is_st = source["is_st"];
	        this.board = source["board"];
	        this.avg_price = source["avg_price"];
	        this.total_shares = source["total_shares"];
	        this.float_shares = source["float_shares"];
	        this.concept = source["concept"];
	        this.industry = source["industry"];
	        this.main_net = source["main_net"];
	        this.main_net_pct = source["main_net_pct"];
	        this.big_net = source["big_net"];
	        this.main_net_ratio = source["main_net_ratio"];
	        this.main_3 = source["main_3"];
	        this.main_5 = source["main_5"];
	        this.main_10 = source["main_10"];
	        this.small_net = source["small_net"];
	        this.zt_yesterday = source["zt_yesterday"];
	        this.board_count = source["board_count"];
	        this.prev_board = source["prev_board"];
	        this.seal_fund = source["seal_fund"];
	        this.seal_ratio = source["seal_ratio"];
	        this.seal_float_ratio = source["seal_float_ratio"];
	        this.seal_first = source["seal_first"];
	        this.seal_last = source["seal_last"];
	        this.seal_breaks = source["seal_breaks"];
	        this.yizi = source["yizi"];
	        this.board_type = source["board_type"];
	        this.limit_reason = source["limit_reason"];
	        this.damian = source["damian"];
	        this.zt_20 = source["zt_20"];
	        this.zb_20 = source["zb_20"];
	        this.lhb_20 = source["lhb_20"];
	        this.lhb_last = source["lhb_last"];
	        this.lhb_net = source["lhb_net"];
	        this.pct_5 = source["pct_5"];
	        this.pct_10 = source["pct_10"];
	        this.pct_20 = source["pct_20"];
	        this.max_20 = source["max_20"];
	        this.amp_5 = source["amp_5"];
	        this.dist_20h = source["dist_20h"];
	        this.dist_60h = source["dist_60h"];
	        this.ma_trend = source["ma_trend"];
	        this.vol_ratio_5 = source["vol_ratio_5"];
	        this.turnover_5 = source["turnover_5"];
	        this.vol_20 = source["vol_20"];
	        this.up_days = source["up_days"];
	        this.down_days = source["down_days"];
	        this.daily_as_of = source["daily_as_of"];
	        this.flow_as_of = source["flow_as_of"];
	    }
	}
	export class ScreenerAggregate {
	    avgChangePct?: number;
	    medianChangePct?: number;
	    upCount: number;
	    downCount: number;
	    flatCount: number;
	    limitUpCount: number;
	    totalAmount: number;
	    leaderCode?: string;
	    leaderName?: string;
	    leaderChangePct?: number;
	
	    static createFrom(source: any = {}) {
	        return new ScreenerAggregate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.avgChangePct = source["avgChangePct"];
	        this.medianChangePct = source["medianChangePct"];
	        this.upCount = source["upCount"];
	        this.downCount = source["downCount"];
	        this.flatCount = source["flatCount"];
	        this.limitUpCount = source["limitUpCount"];
	        this.totalAmount = source["totalAmount"];
	        this.leaderCode = source["leaderCode"];
	        this.leaderName = source["leaderName"];
	        this.leaderChangePct = source["leaderChangePct"];
	    }
	}
	export class ScreenerCatalog {
	    fields: screener.FieldDef[];
	    readyCount: number;
	    blocks?: screener.PatternBlock[];
	    indicatorGlossary?: screener.IndicatorGlossaryEntry[];
	    customIndicators?: screener.CustomIndicatorSpec[];
	    scopes: string[];
	    futureLayers: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenerCatalog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fields = this.convertValues(source["fields"], screener.FieldDef);
	        this.readyCount = source["readyCount"];
	        this.blocks = this.convertValues(source["blocks"], screener.PatternBlock);
	        this.indicatorGlossary = this.convertValues(source["indicatorGlossary"], screener.IndicatorGlossaryEntry);
	        this.customIndicators = this.convertValues(source["customIndicators"], screener.CustomIndicatorSpec);
	        this.scopes = source["scopes"];
	        this.futureLayers = source["futureLayers"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenerHistogramBin {
	    min: number;
	    max: number;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new ScreenerHistogramBin(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.min = source["min"];
	        this.max = source["max"];
	        this.count = source["count"];
	    }
	}
	export class ScreenerHistogram {
	    field: string;
	    label: string;
	    unit?: string;
	    min: number;
	    max: number;
	    bins: ScreenerHistogramBin[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenerHistogram(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.label = source["label"];
	        this.unit = source["unit"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.bins = this.convertValues(source["bins"], ScreenerHistogramBin);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ScreenerRow {
	    sort_score?: number;
	    code: string;
	    name: string;
	    price?: number;
	    open?: number;
	    pre_close?: number;
	    high?: number;
	    low?: number;
	    limit_up?: number;
	    limit_down?: number;
	    limit_up_dist_pct?: number;
	    change_amount?: number;
	    change_pct?: number;
	    open_pct?: number;
	    amplitude?: number;
	    speed?: number;
	    volume?: number;
	    amount?: number;
	    turnover?: number;
	    volume_ratio?: number;
	    total_mv?: number;
	    float_mv?: number;
	    pe_ttm?: number;
	    pe_static?: number;
	    pb?: number;
	    dividend_yield?: number;
	    pe_percentile_3y?: number;
	    pb_percentile_3y?: number;
	    main_net?: number;
	    main_net_pct?: number;
	    sina_net_amount?: number;
	    sina_net_pct?: number;
	    margin_balance?: number;
	    margin_net_buy?: number;
	    northbound_ratio?: number;
	    in_lhb?: boolean;
	    lhb_net_buy?: number;
	    lhb_deal_ratio?: number;
	    lhb_reason?: string;
	    concept_tags?: string;
	    index_tags?: string;
	    earnings_forecast_type?: string;
	    forecast_profit_yoy?: number;
	    unlock_days?: number;
	    reduce_plan?: boolean;
	    buyback_active?: boolean;
	    pledge_ratio?: number;
	    inst_survey_30d?: number;
	    hot_rank?: number;
	    roe?: number;
	    revenue?: number;
	    revenue_yoy?: number;
	    revenue_qoq?: number;
	    net_profit?: number;
	    profit_yoy?: number;
	    profit_qoq?: number;
	    gross_margin?: number;
	    eps?: number;
	    bps?: number;
	    op_cash_per_share?: number;
	    report_date?: string;
	    notice_date?: string;
	    quarter?: string;
	    pct_5d?: number;
	    pct_10d?: number;
	    pct_20d?: number;
	    pct_60d?: number;
	    pct_120d?: number;
	    pct_250d?: number;
	    drawdown_20d?: number;
	    drawdown_60d?: number;
	    pos_60d?: number;
	    vol_ratio_5d?: number;
	    vol_ratio_20d?: number;
	    consec_up?: number;
	    zt_count_10d?: number;
	    zt_count_20d?: number;
	    bias_20?: number;
	    atr14_pct?: number;
	    chip_profit_ratio?: number;
	    industry?: string;
	    board?: string;
	    list_date?: string;
	    list_days?: number;
	    is_st?: boolean;
	    suspended?: boolean;
	    in_zt?: boolean;
	    in_zb?: boolean;
	    in_yzt?: boolean;
	    in_dt?: boolean;
	    board_count?: number;
	    prev_board?: number;
	    days?: number;
	    boards?: number;
	    seal_breaks?: number;
	    seal_fund?: number;
	    seal_amount_ratio?: number;
	    seal_mv_ratio?: number;
	    first_seal?: string;
	    last_seal?: string;
	    board_type?: string;
	    promoted?: boolean;
	    suc_rate?: number;
	    again?: boolean;
	    reason?: string;
	    as_of?: string;
	    hit_reasons?: string[];
	    hit_evidence?: screener.HitEvidence[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenerRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sort_score = source["sort_score"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.open = source["open"];
	        this.pre_close = source["pre_close"];
	        this.high = source["high"];
	        this.low = source["low"];
	        this.limit_up = source["limit_up"];
	        this.limit_down = source["limit_down"];
	        this.limit_up_dist_pct = source["limit_up_dist_pct"];
	        this.change_amount = source["change_amount"];
	        this.change_pct = source["change_pct"];
	        this.open_pct = source["open_pct"];
	        this.amplitude = source["amplitude"];
	        this.speed = source["speed"];
	        this.volume = source["volume"];
	        this.amount = source["amount"];
	        this.turnover = source["turnover"];
	        this.volume_ratio = source["volume_ratio"];
	        this.total_mv = source["total_mv"];
	        this.float_mv = source["float_mv"];
	        this.pe_ttm = source["pe_ttm"];
	        this.pe_static = source["pe_static"];
	        this.pb = source["pb"];
	        this.dividend_yield = source["dividend_yield"];
	        this.pe_percentile_3y = source["pe_percentile_3y"];
	        this.pb_percentile_3y = source["pb_percentile_3y"];
	        this.main_net = source["main_net"];
	        this.main_net_pct = source["main_net_pct"];
	        this.sina_net_amount = source["sina_net_amount"];
	        this.sina_net_pct = source["sina_net_pct"];
	        this.margin_balance = source["margin_balance"];
	        this.margin_net_buy = source["margin_net_buy"];
	        this.northbound_ratio = source["northbound_ratio"];
	        this.in_lhb = source["in_lhb"];
	        this.lhb_net_buy = source["lhb_net_buy"];
	        this.lhb_deal_ratio = source["lhb_deal_ratio"];
	        this.lhb_reason = source["lhb_reason"];
	        this.concept_tags = source["concept_tags"];
	        this.index_tags = source["index_tags"];
	        this.earnings_forecast_type = source["earnings_forecast_type"];
	        this.forecast_profit_yoy = source["forecast_profit_yoy"];
	        this.unlock_days = source["unlock_days"];
	        this.reduce_plan = source["reduce_plan"];
	        this.buyback_active = source["buyback_active"];
	        this.pledge_ratio = source["pledge_ratio"];
	        this.inst_survey_30d = source["inst_survey_30d"];
	        this.hot_rank = source["hot_rank"];
	        this.roe = source["roe"];
	        this.revenue = source["revenue"];
	        this.revenue_yoy = source["revenue_yoy"];
	        this.revenue_qoq = source["revenue_qoq"];
	        this.net_profit = source["net_profit"];
	        this.profit_yoy = source["profit_yoy"];
	        this.profit_qoq = source["profit_qoq"];
	        this.gross_margin = source["gross_margin"];
	        this.eps = source["eps"];
	        this.bps = source["bps"];
	        this.op_cash_per_share = source["op_cash_per_share"];
	        this.report_date = source["report_date"];
	        this.notice_date = source["notice_date"];
	        this.quarter = source["quarter"];
	        this.pct_5d = source["pct_5d"];
	        this.pct_10d = source["pct_10d"];
	        this.pct_20d = source["pct_20d"];
	        this.pct_60d = source["pct_60d"];
	        this.pct_120d = source["pct_120d"];
	        this.pct_250d = source["pct_250d"];
	        this.drawdown_20d = source["drawdown_20d"];
	        this.drawdown_60d = source["drawdown_60d"];
	        this.pos_60d = source["pos_60d"];
	        this.vol_ratio_5d = source["vol_ratio_5d"];
	        this.vol_ratio_20d = source["vol_ratio_20d"];
	        this.consec_up = source["consec_up"];
	        this.zt_count_10d = source["zt_count_10d"];
	        this.zt_count_20d = source["zt_count_20d"];
	        this.bias_20 = source["bias_20"];
	        this.atr14_pct = source["atr14_pct"];
	        this.chip_profit_ratio = source["chip_profit_ratio"];
	        this.industry = source["industry"];
	        this.board = source["board"];
	        this.list_date = source["list_date"];
	        this.list_days = source["list_days"];
	        this.is_st = source["is_st"];
	        this.suspended = source["suspended"];
	        this.in_zt = source["in_zt"];
	        this.in_zb = source["in_zb"];
	        this.in_yzt = source["in_yzt"];
	        this.in_dt = source["in_dt"];
	        this.board_count = source["board_count"];
	        this.prev_board = source["prev_board"];
	        this.days = source["days"];
	        this.boards = source["boards"];
	        this.seal_breaks = source["seal_breaks"];
	        this.seal_fund = source["seal_fund"];
	        this.seal_amount_ratio = source["seal_amount_ratio"];
	        this.seal_mv_ratio = source["seal_mv_ratio"];
	        this.first_seal = source["first_seal"];
	        this.last_seal = source["last_seal"];
	        this.board_type = source["board_type"];
	        this.promoted = source["promoted"];
	        this.suc_rate = source["suc_rate"];
	        this.again = source["again"];
	        this.reason = source["reason"];
	        this.as_of = source["as_of"];
	        this.hit_reasons = source["hit_reasons"];
	        this.hit_evidence = this.convertValues(source["hit_evidence"], screener.HitEvidence);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenerResult {
	    ruleFunnel?: screener.RuleFunnelStat[];
	    unknownItems?: screener.ScreenerUnknownItem[];
	    groups?: screener.ScreenerGroupAggregate[];
	    spec: screener.ScreenSpec;
	    rows: ScreenerRow[];
	    universeCount: number;
	    scopeCount: number;
	    evaluableCount: number;
	    unknownCount?: number;
	    matchedCount: number;
	    dataStatus?: string;
	    targetDate?: string;
	    quoteDate?: string;
	    pendingSettlement?: boolean;
	    truncated: boolean;
	    summary: ScreenerAggregate;
	    histograms: ScreenerHistogram[];
	    asOf: string;
	    fetchedAt: string;
	    provider: string;
	    stale: boolean;
	    archiveDays?: number;
	    archiveMissing?: number;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenerResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ruleFunnel = this.convertValues(source["ruleFunnel"], screener.RuleFunnelStat);
	        this.unknownItems = this.convertValues(source["unknownItems"], screener.ScreenerUnknownItem);
	        this.groups = this.convertValues(source["groups"], screener.ScreenerGroupAggregate);
	        this.spec = this.convertValues(source["spec"], screener.ScreenSpec);
	        this.rows = this.convertValues(source["rows"], ScreenerRow);
	        this.universeCount = source["universeCount"];
	        this.scopeCount = source["scopeCount"];
	        this.evaluableCount = source["evaluableCount"];
	        this.unknownCount = source["unknownCount"];
	        this.matchedCount = source["matchedCount"];
	        this.dataStatus = source["dataStatus"];
	        this.targetDate = source["targetDate"];
	        this.quoteDate = source["quoteDate"];
	        this.pendingSettlement = source["pendingSettlement"];
	        this.truncated = source["truncated"];
	        this.summary = this.convertValues(source["summary"], ScreenerAggregate);
	        this.histograms = this.convertValues(source["histograms"], ScreenerHistogram);
	        this.asOf = source["asOf"];
	        this.fetchedAt = source["fetchedAt"];
	        this.provider = source["provider"];
	        this.stale = source["stale"];
	        this.archiveDays = source["archiveDays"];
	        this.archiveMissing = source["archiveMissing"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ScreenerStudyRequest {
	    spec: screener.ScreenSpec;
	    expressions?: string[];
	    lookbackDays?: number;
	    startDate?: string;
	    endDate?: string;
	    cooldownDays?: number;
	    horizons?: number[];
	    maxHits?: number;
	
	    static createFrom(source: any = {}) {
	        return new ScreenerStudyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.spec = this.convertValues(source["spec"], screener.ScreenSpec);
	        this.expressions = source["expressions"];
	        this.lookbackDays = source["lookbackDays"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.cooldownDays = source["cooldownDays"];
	        this.horizons = source["horizons"];
	        this.maxHits = source["maxHits"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SettingConfig {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    tushareToken: string;
	    localPushEnable: boolean;
	    dingPushEnable: boolean;
	    dingRobot: string;
	    feishuPushEnable: boolean;
	    feishuRobot: string;
	    feishuSecret: string;
	    feishuBotEnable: boolean;
	    feishuAppId: string;
	    feishuAppSecret: string;
	    feishuBotAiConfigId: number;
	    feishuBotSysPromptId: number;
	    feishuBotEnableTools: boolean;
	    feishuBotThinking: boolean;
	    feishuBotMemoryEnable: boolean;
	    feishuBotAgentMode: string;
	    updateBasicInfoOnStart: boolean;
	    refreshInterval: number;
	    openAiEnable: boolean;
	    prompt: string;
	    updateChannel: string;
	    questionTemplate: string;
	    crawlTimeOut: number;
	    kDays: number;
	    enableDanmu: boolean;
	    browserPath: string;
	    enableNews: boolean;
	    darkTheme: boolean;
	    browserPoolSize: number;
	    enableFund: boolean;
	    enablePushNews: boolean;
	    enableOnlyPushRedNews: boolean;
	    httpProxy: string;
	    httpProxyEnabled: boolean;
	    httpProxyMode: string;
	    qgqpBId: string;
	    iwencaiApiKey: string;
	    emApiKey: string;
	    windowWidth: number;
	    windowHeight: number;
	    aiConfigs: AIConfig[];
	
	    static createFrom(source: any = {}) {
	        return new SettingConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.tushareToken = source["tushareToken"];
	        this.localPushEnable = source["localPushEnable"];
	        this.dingPushEnable = source["dingPushEnable"];
	        this.dingRobot = source["dingRobot"];
	        this.feishuPushEnable = source["feishuPushEnable"];
	        this.feishuRobot = source["feishuRobot"];
	        this.feishuSecret = source["feishuSecret"];
	        this.feishuBotEnable = source["feishuBotEnable"];
	        this.feishuAppId = source["feishuAppId"];
	        this.feishuAppSecret = source["feishuAppSecret"];
	        this.feishuBotAiConfigId = source["feishuBotAiConfigId"];
	        this.feishuBotSysPromptId = source["feishuBotSysPromptId"];
	        this.feishuBotEnableTools = source["feishuBotEnableTools"];
	        this.feishuBotThinking = source["feishuBotThinking"];
	        this.feishuBotMemoryEnable = source["feishuBotMemoryEnable"];
	        this.feishuBotAgentMode = source["feishuBotAgentMode"];
	        this.updateBasicInfoOnStart = source["updateBasicInfoOnStart"];
	        this.refreshInterval = source["refreshInterval"];
	        this.openAiEnable = source["openAiEnable"];
	        this.prompt = source["prompt"];
	        this.updateChannel = source["updateChannel"];
	        this.questionTemplate = source["questionTemplate"];
	        this.crawlTimeOut = source["crawlTimeOut"];
	        this.kDays = source["kDays"];
	        this.enableDanmu = source["enableDanmu"];
	        this.browserPath = source["browserPath"];
	        this.enableNews = source["enableNews"];
	        this.darkTheme = source["darkTheme"];
	        this.browserPoolSize = source["browserPoolSize"];
	        this.enableFund = source["enableFund"];
	        this.enablePushNews = source["enablePushNews"];
	        this.enableOnlyPushRedNews = source["enableOnlyPushRedNews"];
	        this.httpProxy = source["httpProxy"];
	        this.httpProxyEnabled = source["httpProxyEnabled"];
	        this.httpProxyMode = source["httpProxyMode"];
	        this.qgqpBId = source["qgqpBId"];
	        this.iwencaiApiKey = source["iwencaiApiKey"];
	        this.emApiKey = source["emApiKey"];
	        this.windowWidth = source["windowWidth"];
	        this.windowHeight = source["windowHeight"];
	        this.aiConfigs = this.convertValues(source["aiConfigs"], AIConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockChangeItem {
	    time: string;
	    code: string;
	    name: string;
	    market: number;
	    changeType: number;
	    typeName: string;
	    volume: number;
	    price: number;
	    changeRate: number;
	    amount: number;
	    industry: string;
	    concept: string;
	
	    static createFrom(source: any = {}) {
	        return new StockChangeItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.market = source["market"];
	        this.changeType = source["changeType"];
	        this.typeName = source["typeName"];
	        this.volume = source["volume"];
	        this.price = source["price"];
	        this.changeRate = source["changeRate"];
	        this.amount = source["amount"];
	        this.industry = source["industry"];
	        this.concept = source["concept"];
	    }
	}
	export class StockChangesResponse {
	    totalCount: number;
	    data: StockChangeItem[];
	    asOf?: string;
	    status: string;
	    stale: boolean;
	    tradeDate?: string;
	    fetchedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new StockChangesResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalCount = source["totalCount"];
	        this.data = this.convertValues(source["data"], StockChangeItem);
	        this.asOf = source["asOf"];
	        this.status = source["status"];
	        this.stale = source["stale"];
	        this.tradeDate = source["tradeDate"];
	        this.fetchedAt = source["fetchedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockInfo {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    "日期": string;
	    "时间": string;
	    "股票代码": string;
	    "股票名称": string;
	    "上次当前价格": number;
	    "当前价格": string;
	    "成交的股票数": string;
	    "成交金额": string;
	    "今日开盘价": string;
	    "昨日收盘价": string;
	    "今日最高价": string;
	    "今日最低价": string;
	    "竞买价": string;
	    "竞卖价": string;
	    "买一报价": string;
	    "买一申报": string;
	    "买二报价": string;
	    "买二申报": string;
	    "买三报价": string;
	    "买三申报": string;
	    "买四报价": string;
	    "买四申报": string;
	    "买五报价": string;
	    "买五申报": string;
	    "卖一报价": string;
	    "卖一申报": string;
	    "卖二报价": string;
	    "卖二申报": string;
	    "卖三报价": string;
	    "卖三申报": string;
	    "卖四报价": string;
	    "卖四申报": string;
	    "卖五报价": string;
	    "卖五申报": string;
	    "市场": string;
	    "盘前盘后": string;
	    "盘前盘后涨跌幅": string;
	    changePercent: number;
	    changePrice: number;
	    highRate: number;
	    lowRate: number;
	    costPrice: number;
	    costVolume: number;
	    profit: number;
	    profitAmount: number;
	    profitAmountToday: number;
	    sort: number;
	    alarmChangePercent: number;
	    alarmPrice: number;
	    "量比": string;
	    Groups: GroupStock[];
	
	    static createFrom(source: any = {}) {
	        return new StockInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this["日期"] = source["日期"];
	        this["时间"] = source["时间"];
	        this["股票代码"] = source["股票代码"];
	        this["股票名称"] = source["股票名称"];
	        this["上次当前价格"] = source["上次当前价格"];
	        this["当前价格"] = source["当前价格"];
	        this["成交的股票数"] = source["成交的股票数"];
	        this["成交金额"] = source["成交金额"];
	        this["今日开盘价"] = source["今日开盘价"];
	        this["昨日收盘价"] = source["昨日收盘价"];
	        this["今日最高价"] = source["今日最高价"];
	        this["今日最低价"] = source["今日最低价"];
	        this["竞买价"] = source["竞买价"];
	        this["竞卖价"] = source["竞卖价"];
	        this["买一报价"] = source["买一报价"];
	        this["买一申报"] = source["买一申报"];
	        this["买二报价"] = source["买二报价"];
	        this["买二申报"] = source["买二申报"];
	        this["买三报价"] = source["买三报价"];
	        this["买三申报"] = source["买三申报"];
	        this["买四报价"] = source["买四报价"];
	        this["买四申报"] = source["买四申报"];
	        this["买五报价"] = source["买五报价"];
	        this["买五申报"] = source["买五申报"];
	        this["卖一报价"] = source["卖一报价"];
	        this["卖一申报"] = source["卖一申报"];
	        this["卖二报价"] = source["卖二报价"];
	        this["卖二申报"] = source["卖二申报"];
	        this["卖三报价"] = source["卖三报价"];
	        this["卖三申报"] = source["卖三申报"];
	        this["卖四报价"] = source["卖四报价"];
	        this["卖四申报"] = source["卖四申报"];
	        this["卖五报价"] = source["卖五报价"];
	        this["卖五申报"] = source["卖五申报"];
	        this["市场"] = source["市场"];
	        this["盘前盘后"] = source["盘前盘后"];
	        this["盘前盘后涨跌幅"] = source["盘前盘后涨跌幅"];
	        this.changePercent = source["changePercent"];
	        this.changePrice = source["changePrice"];
	        this.highRate = source["highRate"];
	        this.lowRate = source["lowRate"];
	        this.costPrice = source["costPrice"];
	        this.costVolume = source["costVolume"];
	        this.profit = source["profit"];
	        this.profitAmount = source["profitAmount"];
	        this.profitAmountToday = source["profitAmountToday"];
	        this.sort = source["sort"];
	        this.alarmChangePercent = source["alarmChangePercent"];
	        this.alarmPrice = source["alarmPrice"];
	        this["量比"] = source["量比"];
	        this.Groups = this.convertValues(source["Groups"], GroupStock);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TdxMinuteTimeData {
	    time: string;
	    price: number;
	    avg: number;
	    vol: number;
	
	    static createFrom(source: any = {}) {
	        return new TdxMinuteTimeData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.price = source["price"];
	        this.avg = source["avg"];
	        this.vol = source["vol"];
	    }
	}
	export class TdxMinuteTimeDataBundle {
	    stockCode: string;
	    date: string;
	    preClose: number;
	    open: number;
	    high: number;
	    low: number;
	    close: number;
	    vol: number;
	    amount: number;
	    items: TdxMinuteTimeData[];
	
	    static createFrom(source: any = {}) {
	        return new TdxMinuteTimeDataBundle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stockCode = source["stockCode"];
	        this.date = source["date"];
	        this.preClose = source["preClose"];
	        this.open = source["open"];
	        this.high = source["high"];
	        this.low = source["low"];
	        this.close = source["close"];
	        this.vol = source["vol"];
	        this.amount = source["amount"];
	        this.items = this.convertValues(source["items"], TdxMinuteTimeData);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TradingRecordItem {
	    ID: number;
	    StockCode: string;
	    StockName: string;
	    Direction: string;
	    Price: number;
	    Volume: number;
	    Amount: number;
	    // Go type: time
	    TradingTime: any;
	    Reason: string;
	    StopLossPrice: number;
	    TakeProfitPrice: number;
	    Fee: number;
	    MarketValue: number;
	    Mindset: string;
	    recordedClosePrice: number;
	    recordedPriceKind: string;
	    recordedPriceDate: string;
	    recordedPriceSource: string;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    closePrice: number;
	    profitAmount: number;
	    profitPercent: number;
	    closePriceKind: string;
	    closePriceDate: string;
	    closePriceSource: string;
	    profitKnown: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TradingRecordItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.StockCode = source["StockCode"];
	        this.StockName = source["StockName"];
	        this.Direction = source["Direction"];
	        this.Price = source["Price"];
	        this.Volume = source["Volume"];
	        this.Amount = source["Amount"];
	        this.TradingTime = this.convertValues(source["TradingTime"], null);
	        this.Reason = source["Reason"];
	        this.StopLossPrice = source["StopLossPrice"];
	        this.TakeProfitPrice = source["TakeProfitPrice"];
	        this.Fee = source["Fee"];
	        this.MarketValue = source["MarketValue"];
	        this.Mindset = source["Mindset"];
	        this.recordedClosePrice = source["recordedClosePrice"];
	        this.recordedPriceKind = source["recordedPriceKind"];
	        this.recordedPriceDate = source["recordedPriceDate"];
	        this.recordedPriceSource = source["recordedPriceSource"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.closePrice = source["closePrice"];
	        this.profitAmount = source["profitAmount"];
	        this.profitPercent = source["profitPercent"];
	        this.closePriceKind = source["closePriceKind"];
	        this.closePriceDate = source["closePriceDate"];
	        this.closePriceSource = source["closePriceSource"];
	        this.profitKnown = source["profitKnown"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TradingRecordListQuery {
	    page: number;
	    pageSize: number;
	    keyword: string;
	    direction: string;
	    startDate: string;
	    endDate: string;
	
	    static createFrom(source: any = {}) {
	        return new TradingRecordListQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.keyword = source["keyword"];
	        this.direction = source["direction"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	    }
	}
	export class TradingRecordPageData {
	    list: TradingRecordItem[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new TradingRecordPageData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], TradingRecordItem);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TradingValuation {
	    state: string;
	    unpricedCodes: string[];
	    unpricedCount: number;
	    valuedHoldingsCost: number;
	    unvaluedHoldingsCost: number;
	    currentValueKnown: boolean;
	    totalProfitKnown: boolean;
	    profitRateKnown: boolean;
	    errors?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new TradingValuation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.unpricedCodes = source["unpricedCodes"];
	        this.unpricedCount = source["unpricedCount"];
	        this.valuedHoldingsCost = source["valuedHoldingsCost"];
	        this.unvaluedHoldingsCost = source["unvaluedHoldingsCost"];
	        this.currentValueKnown = source["currentValueKnown"];
	        this.totalProfitKnown = source["totalProfitKnown"];
	        this.profitRateKnown = source["profitRateKnown"];
	        this.errors = source["errors"];
	    }
	}
	export class TradingRecordStatistics {
	    totalBuyAmount: number;
	    totalSellAmount: number;
	    totalProfit: number;
	    profitRate: number;
	    holdingsAmount: number;
	    currentValue: number;
	    stockCount: number;
	    realizedProfit: number;
	    unrealizedProfit: number;
	    totalFee: number;
	    costOfSoldShares: number;
	    valuation: TradingValuation;
	    todayBuyAmount: number;
	    todaySellAmount: number;
	    todayRealizedProfit: number;
	    todayFloatingProfit: number;
	    todayProfit: number;
	    todayProfitRate: number;
	
	    static createFrom(source: any = {}) {
	        return new TradingRecordStatistics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalBuyAmount = source["totalBuyAmount"];
	        this.totalSellAmount = source["totalSellAmount"];
	        this.totalProfit = source["totalProfit"];
	        this.profitRate = source["profitRate"];
	        this.holdingsAmount = source["holdingsAmount"];
	        this.currentValue = source["currentValue"];
	        this.stockCount = source["stockCount"];
	        this.realizedProfit = source["realizedProfit"];
	        this.unrealizedProfit = source["unrealizedProfit"];
	        this.totalFee = source["totalFee"];
	        this.costOfSoldShares = source["costOfSoldShares"];
	        this.valuation = this.convertValues(source["valuation"], TradingValuation);
	        this.todayBuyAmount = source["todayBuyAmount"];
	        this.todaySellAmount = source["todaySellAmount"];
	        this.todayRealizedProfit = source["todayRealizedProfit"];
	        this.todayFloatingProfit = source["todayFloatingProfit"];
	        this.todayProfit = source["todayProfit"];
	        this.todayProfitRate = source["todayProfitRate"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class AiModelInfo {
	    modelName: string;
	    maxTokens: number;
	    contextWindow: number;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new AiModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.modelName = source["modelName"];
	        this.maxTokens = source["maxTokens"];
	        this.contextWindow = source["contextWindow"];
	        this.source = source["source"];
	    }
	}
	export class DesktopMCPStatus {
	    running: boolean;
	    command?: string;
	    args?: string[];
	    allowed_commands: string[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new DesktopMCPStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.allowed_commands = source["allowed_commands"];
	        this.error = source["error"];
	    }
	}
	export class WatchQuote {
	    code: string;
	    name: string;
	    price: number;
	    preClose: number;
	    open: number;
	    high: number;
	    low: number;
	    volume: number;
	    amount: number;
	    volumeRatio: number;
	    changePercent?: number;
	    changeAmount?: number;
	    openPct?: number;
	    amplitude?: number;
	    bidVolume: number;
	    askVolume: number;
	    date: string;
	    time: string;
	    provider: string;
	
	    static createFrom(source: any = {}) {
	        return new WatchQuote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.preClose = source["preClose"];
	        this.open = source["open"];
	        this.high = source["high"];
	        this.low = source["low"];
	        this.volume = source["volume"];
	        this.amount = source["amount"];
	        this.volumeRatio = source["volumeRatio"];
	        this.changePercent = source["changePercent"];
	        this.changeAmount = source["changeAmount"];
	        this.openPct = source["openPct"];
	        this.amplitude = source["amplitude"];
	        this.bidVolume = source["bidVolume"];
	        this.askVolume = source["askVolume"];
	        this.date = source["date"];
	        this.time = source["time"];
	        this.provider = source["provider"];
	    }
	}

}

export namespace market {
	
	export class AmountPoint {
	    time: string;
	    cum: number;
	
	    static createFrom(source: any = {}) {
	        return new AmountPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.cum = source["cum"];
	    }
	}
	export class AmountTrend {
	    today: AmountPoint[];
	    prev: AmountPoint[];
	    today_total: number;
	    today_sh: number;
	    today_sz: number;
	    prev_total: number;
	    prev_at_now: number;
	    diff_pct: number;
	    today_date: string;
	    prev_date: string;
	    last_time: string;
	    provider?: string;
	    today_incomplete?: string;
	
	    static createFrom(source: any = {}) {
	        return new AmountTrend(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.today = this.convertValues(source["today"], AmountPoint);
	        this.prev = this.convertValues(source["prev"], AmountPoint);
	        this.today_total = source["today_total"];
	        this.today_sh = source["today_sh"];
	        this.today_sz = source["today_sz"];
	        this.prev_total = source["prev_total"];
	        this.prev_at_now = source["prev_at_now"];
	        this.diff_pct = source["diff_pct"];
	        this.today_date = source["today_date"];
	        this.prev_date = source["prev_date"];
	        this.last_time = source["last_time"];
	        this.provider = source["provider"];
	        this.today_incomplete = source["today_incomplete"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BoardRankRow {
	    rank?: number;
	    as_of?: string;
	    code: string;
	    name: string;
	    price?: number;
	    change_pct?: number;
	    main_net?: number;
	    main_pct?: number;
	    up_count?: number;
	    down_count?: number;
	    leader?: string;
	    leader_code?: string;
	    leader_pct?: number;
	    super_large_net?: number;
	    large_net?: number;
	    medium_net?: number;
	    small_net?: number;
	
	    static createFrom(source: any = {}) {
	        return new BoardRankRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rank = source["rank"];
	        this.as_of = source["as_of"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.main_net = source["main_net"];
	        this.main_pct = source["main_pct"];
	        this.up_count = source["up_count"];
	        this.down_count = source["down_count"];
	        this.leader = source["leader"];
	        this.leader_code = source["leader_code"];
	        this.leader_pct = source["leader_pct"];
	        this.super_large_net = source["super_large_net"];
	        this.large_net = source["large_net"];
	        this.medium_net = source["medium_net"];
	        this.small_net = source["small_net"];
	    }
	}
	export class BoardRankResult {
	    fetched_at?: string;
	    type: string;
	    sort: string;
	    asc: boolean;
	    limit: number;
	    total: number;
	    rows: BoardRankRow[];
	    as_of: string;
	    as_of_from_rows: boolean;
	    provider?: string;
	    error?: string;
	    status?: string;
	    layer?: string;
	    issues?: contract.Issue[];
	    tried?: contract.Attempt[];
	
	    static createFrom(source: any = {}) {
	        return new BoardRankResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fetched_at = source["fetched_at"];
	        this.type = source["type"];
	        this.sort = source["sort"];
	        this.asc = source["asc"];
	        this.limit = source["limit"];
	        this.total = source["total"];
	        this.rows = this.convertValues(source["rows"], BoardRankRow);
	        this.as_of = source["as_of"];
	        this.as_of_from_rows = source["as_of_from_rows"];
	        this.provider = source["provider"];
	        this.error = source["error"];
	        this.status = source["status"];
	        this.layer = source["layer"];
	        this.issues = this.convertValues(source["issues"], contract.Issue);
	        this.tried = this.convertValues(source["tried"], contract.Attempt);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class BreadthBin {
	    key: string;
	    label: string;
	    direction: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new BreadthBin(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.direction = source["direction"];
	        this.count = source["count"];
	    }
	}
	export class BreadthHistoryDay {
	    date: string;
	    up: number;
	    down: number;
	    flat: number;
	    sample: number;
	    bin_counts?: number[];
	    source: string;
	    status: string;
	    as_of?: string;
	    fetched_at?: string;
	    universe?: number;
	    quoted?: number;
	    phase?: string;
	    note?: string;
	    amount_yuan?: number;
	    median_pct?: number;
	
	    static createFrom(source: any = {}) {
	        return new BreadthHistoryDay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.up = source["up"];
	        this.down = source["down"];
	        this.flat = source["flat"];
	        this.sample = source["sample"];
	        this.bin_counts = source["bin_counts"];
	        this.source = source["source"];
	        this.status = source["status"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.universe = source["universe"];
	        this.quoted = source["quoted"];
	        this.phase = source["phase"];
	        this.note = source["note"];
	        this.amount_yuan = source["amount_yuan"];
	        this.median_pct = source["median_pct"];
	    }
	}
	export class BreadthHistory {
	    days: BreadthHistoryDay[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new BreadthHistory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.days = this.convertValues(source["days"], BreadthHistoryDay);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class IndexQuoteItem {
	    provider?: string;
	    as_of?: string;
	    fetched_at?: string;
	    secu_code: string;
	    secu_name: string;
	    last_px: number;
	    change: number;
	    change_px: number;
	
	    static createFrom(source: any = {}) {
	        return new IndexQuoteItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.secu_code = source["secu_code"];
	        this.secu_name = source["secu_name"];
	        this.last_px = source["last_px"];
	        this.change = source["change"];
	        this.change_px = source["change_px"];
	    }
	}
	export class TrendPoint {
	    time: string;
	    price: number;
	    amount?: number;
	
	    static createFrom(source: any = {}) {
	        return new TrendPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.price = source["price"];
	        this.amount = source["amount"];
	    }
	}
	export class IndexTrend {
	    code: string;
	    name: string;
	    date: string;
	    preclose: number;
	    price: number;
	    change_pct: number;
	    points: TrendPoint[];
	    provider?: string;
	    prev_date?: string;
	    prev_at_now?: number;
	    prev_at_now_time?: string;
	    prev_change_pct_at_now?: number;
	
	    static createFrom(source: any = {}) {
	        return new IndexTrend(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.date = source["date"];
	        this.preclose = source["preclose"];
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.points = this.convertValues(source["points"], TrendPoint);
	        this.provider = source["provider"];
	        this.prev_date = source["prev_date"];
	        this.prev_at_now = source["prev_at_now"];
	        this.prev_at_now_time = source["prev_at_now_time"];
	        this.prev_change_pct_at_now = source["prev_change_pct_at_now"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LadderStep {
	    boards: number;
	    count: number;
	    names?: string[];
	    codes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new LadderStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.boards = source["boards"];
	        this.count = source["count"];
	        this.names = source["names"];
	        this.codes = source["codes"];
	    }
	}
	export class LadderDay {
	    date: string;
	    total: number;
	    max_board: number;
	    lian_ban: number;
	    steps: LadderStep[];
	    layer?: string;
	    provider?: string;
	    fetched_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new LadderDay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.total = source["total"];
	        this.max_board = source["max_board"];
	        this.lian_ban = source["lian_ban"];
	        this.steps = this.convertValues(source["steps"], LadderStep);
	        this.layer = source["layer"];
	        this.provider = source["provider"];
	        this.fetched_at = source["fetched_at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class LadderSummary {
	    latest_date?: string;
	    latest_max_board?: number;
	    prev_max_board?: number;
	    height_delta?: number;
	    period_max_board: number;
	    latest_total?: number;
	    prev_total?: number;
	    phase_label?: string;
	    height_series?: number[];
	    zt_series?: number[];
	    lian_ban_series?: number[];
	
	    static createFrom(source: any = {}) {
	        return new LadderSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.latest_date = source["latest_date"];
	        this.latest_max_board = source["latest_max_board"];
	        this.prev_max_board = source["prev_max_board"];
	        this.height_delta = source["height_delta"];
	        this.period_max_board = source["period_max_board"];
	        this.latest_total = source["latest_total"];
	        this.prev_total = source["prev_total"];
	        this.phase_label = source["phase_label"];
	        this.height_series = source["height_series"];
	        this.zt_series = source["zt_series"];
	        this.lian_ban_series = source["lian_ban_series"];
	    }
	}
	export class MarketIndexQuote {
	    provider?: string;
	    as_of?: string;
	    code: string;
	    name: string;
	    price?: number;
	    change_pct?: number;
	    change_amt?: number;
	    amount?: number;
	
	    static createFrom(source: any = {}) {
	        return new MarketIndexQuote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.as_of = source["as_of"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.change_amt = source["change_amt"];
	        this.amount = source["amount"];
	    }
	}
	export class MarketOverview {
	    provider?: string;
	    indices: MarketIndexQuote[];
	    index_fetched_at?: string;
	    amount_sh?: number;
	    amount_sz?: number;
	    amount_total?: number;
	    amount_as_of?: string;
	    amount_provider?: string;
	    up: number;
	    down: number;
	    flat: number;
	    suspended: number;
	    unknown: number;
	    limit_up: number;
	    limit_down: number;
	    bins: BreadthBin[];
	    median?: number;
	    sample: number;
	    universe: number;
	    quoted: number;
	    date?: string;
	    as_of: string;
	    fetched_at: string;
	    stale: boolean;
	    error?: string;
	    index_error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MarketOverview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.indices = this.convertValues(source["indices"], MarketIndexQuote);
	        this.index_fetched_at = source["index_fetched_at"];
	        this.amount_sh = source["amount_sh"];
	        this.amount_sz = source["amount_sz"];
	        this.amount_total = source["amount_total"];
	        this.amount_as_of = source["amount_as_of"];
	        this.amount_provider = source["amount_provider"];
	        this.up = source["up"];
	        this.down = source["down"];
	        this.flat = source["flat"];
	        this.suspended = source["suspended"];
	        this.unknown = source["unknown"];
	        this.limit_up = source["limit_up"];
	        this.limit_down = source["limit_down"];
	        this.bins = this.convertValues(source["bins"], BreadthBin);
	        this.median = source["median"];
	        this.sample = source["sample"];
	        this.universe = source["universe"];
	        this.quoted = source["quoted"];
	        this.date = source["date"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.stale = source["stale"];
	        this.error = source["error"];
	        this.index_error = source["index_error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MarketRankRequest {
	    field: string;
	    asc: boolean;
	    limit: number;
	    boards?: string[];
	    exclude_st?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MarketRankRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.asc = source["asc"];
	        this.limit = source["limit"];
	        this.boards = source["boards"];
	        this.exclude_st = source["exclude_st"];
	    }
	}
	export class MarketSnapshotRow {
	    code: string;
	    name: string;
	    price?: number;
	    open?: number;
	    open_pct?: number;
	    pre_close?: number;
	    high?: number;
	    low?: number;
	    limit_up?: number;
	    limit_down?: number;
	    amplitude?: number;
	    pe_ttm?: number;
	    pe_static?: number;
	    pb?: number;
	    dividend_yield?: number;
	    list_date?: string;
	    suspended?: boolean;
	    change_pct?: number;
	    speed?: number;
	    volume?: number;
	    amount?: number;
	    turnover?: number;
	    volume_ratio?: number;
	    total_mv?: number;
	    float_mv?: number;
	    main_net?: number;
	    main_net_pct?: number;
	    industry?: string;
	    board?: string;
	    is_st?: boolean;
	    as_of?: string;
	
	    static createFrom(source: any = {}) {
	        return new MarketSnapshotRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.open = source["open"];
	        this.open_pct = source["open_pct"];
	        this.pre_close = source["pre_close"];
	        this.high = source["high"];
	        this.low = source["low"];
	        this.limit_up = source["limit_up"];
	        this.limit_down = source["limit_down"];
	        this.amplitude = source["amplitude"];
	        this.pe_ttm = source["pe_ttm"];
	        this.pe_static = source["pe_static"];
	        this.pb = source["pb"];
	        this.dividend_yield = source["dividend_yield"];
	        this.list_date = source["list_date"];
	        this.suspended = source["suspended"];
	        this.change_pct = source["change_pct"];
	        this.speed = source["speed"];
	        this.volume = source["volume"];
	        this.amount = source["amount"];
	        this.turnover = source["turnover"];
	        this.volume_ratio = source["volume_ratio"];
	        this.total_mv = source["total_mv"];
	        this.float_mv = source["float_mv"];
	        this.main_net = source["main_net"];
	        this.main_net_pct = source["main_net_pct"];
	        this.industry = source["industry"];
	        this.board = source["board"];
	        this.is_st = source["is_st"];
	        this.as_of = source["as_of"];
	    }
	}
	export class MarketRankResult {
	    provider?: string;
	    rows: MarketSnapshotRow[];
	    field: string;
	    asc: boolean;
	    universe: number;
	    quoted: number;
	    empty_count?: number;
	    matched: number;
	    as_of: string;
	    fetched_at: string;
	    stale: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MarketRankResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.rows = this.convertValues(source["rows"], MarketSnapshotRow);
	        this.field = source["field"];
	        this.asc = source["asc"];
	        this.universe = source["universe"];
	        this.quoted = source["quoted"];
	        this.empty_count = source["empty_count"];
	        this.matched = source["matched"];
	        this.as_of = source["as_of"];
	        this.fetched_at = source["fetched_at"];
	        this.stale = source["stale"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class MarketTrend {
	    fetched_at?: string;
	    indices: IndexTrend[];
	    amount: AmountTrend;
	    as_of: string;
	    provider?: string;
	    error?: string;
	    stale?: boolean;
	    retry_error: string;
	
	    static createFrom(source: any = {}) {
	        return new MarketTrend(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fetched_at = source["fetched_at"];
	        this.indices = this.convertValues(source["indices"], IndexTrend);
	        this.amount = this.convertValues(source["amount"], AmountTrend);
	        this.as_of = source["as_of"];
	        this.provider = source["provider"];
	        this.error = source["error"];
	        this.stale = source["stale"];
	        this.retry_error = source["retry_error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MetricPosition {
	    pct?: number;
	    samples: number;
	    from?: string;
	    to?: string;
	    basis: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new MetricPosition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pct = source["pct"];
	        this.samples = source["samples"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.basis = source["basis"];
	        this.reason = source["reason"];
	    }
	}
	export class MinutePoint {
	    time: string;
	    price?: number;
	    volume?: number;
	
	    static createFrom(source: any = {}) {
	        return new MinutePoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.price = source["price"];
	        this.volume = source["volume"];
	    }
	}
	export class MinuteSpark {
	    code: string;
	    date: string;
	    pre_close: number;
	    points: MinutePoint[];
	    provider?: string;
	    stale?: boolean;
	    fetched_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new MinuteSpark(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.date = source["date"];
	        this.pre_close = source["pre_close"];
	        this.points = this.convertValues(source["points"], MinutePoint);
	        this.provider = source["provider"];
	        this.stale = source["stale"];
	        this.fetched_at = source["fetched_at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MinuteSparks {
	    items: MinuteSpark[];
	    errors?: Record<string, string>;
	    fetched_at: string;
	    trade_date: string;
	    stale?: boolean;
	    retry_error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MinuteSparks(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], MinuteSpark);
	        this.errors = source["errors"];
	        this.fetched_at = source["fetched_at"];
	        this.trade_date = source["trade_date"];
	        this.stale = source["stale"];
	        this.retry_error = source["retry_error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PoolCounts {
	    zt: number;
	    zb: number;
	    dt: number;
	    yzt: number;
	    first_board: number;
	    lian_ban: number;
	    yzt_promoted: number;
	    yzt_broken: number;
	    seal_rate: number;
	    break_rate: number;
	    max_board: number;
	    max_names?: string[];
	    y_rate: number;
	    y_avg_change: number;
	    y_red_rate: number;
	
	    static createFrom(source: any = {}) {
	        return new PoolCounts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.zt = source["zt"];
	        this.zb = source["zb"];
	        this.dt = source["dt"];
	        this.yzt = source["yzt"];
	        this.first_board = source["first_board"];
	        this.lian_ban = source["lian_ban"];
	        this.yzt_promoted = source["yzt_promoted"];
	        this.yzt_broken = source["yzt_broken"];
	        this.seal_rate = source["seal_rate"];
	        this.break_rate = source["break_rate"];
	        this.max_board = source["max_board"];
	        this.max_names = source["max_names"];
	        this.y_rate = source["y_rate"];
	        this.y_avg_change = source["y_avg_change"];
	        this.y_red_rate = source["y_red_rate"];
	    }
	}
	export class PoolLadderTheme {
	    name: string;
	    count: number;
	    max_board: number;
	    codes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PoolLadderTheme(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.count = source["count"];
	        this.max_board = source["max_board"];
	        this.codes = source["codes"];
	    }
	}
	export class PoolPromotionRung {
	    boards: number;
	    label: string;
	    today_count: number;
	    prev_base_count?: number;
	    promo_rate?: number;
	    prev_avg_pct?: number;
	    names?: string[];
	    codes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PoolPromotionRung(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.boards = source["boards"];
	        this.label = source["label"];
	        this.today_count = source["today_count"];
	        this.prev_base_count = source["prev_base_count"];
	        this.promo_rate = source["promo_rate"];
	        this.prev_avg_pct = source["prev_avg_pct"];
	        this.names = source["names"];
	        this.codes = source["codes"];
	    }
	}
	export class PoolIndustryGroup {
	    name: string;
	    count: number;
	    share_pct: number;
	
	    static createFrom(source: any = {}) {
	        return new PoolIndustryGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.count = source["count"];
	        this.share_pct = source["share_pct"];
	    }
	}
	export class PoolStockBrief {
	    code: string;
	    name: string;
	    boards: number;
	    board_type?: string;
	    first_seal?: string;
	    seal_fund?: number;
	    seal_fund_wan?: number;
	    amount_yi?: number;
	    seal_mv_ratio_pct?: number;
	    seal_amount_ratio?: number;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new PoolStockBrief(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.boards = source["boards"];
	        this.board_type = source["board_type"];
	        this.first_seal = source["first_seal"];
	        this.seal_fund = source["seal_fund"];
	        this.seal_fund_wan = source["seal_fund_wan"];
	        this.amount_yi = source["amount_yi"];
	        this.seal_mv_ratio_pct = source["seal_mv_ratio_pct"];
	        this.seal_amount_ratio = source["seal_amount_ratio"];
	        this.reason = source["reason"];
	    }
	}
	export class PoolThemeGroup {
	    name: string;
	    count: number;
	    share_pct: number;
	    max_board?: number;
	    amount?: number;
	    leader_code: string;
	    leader_name: string;
	    codes?: string[];
	    members?: PoolStockBrief[];
	
	    static createFrom(source: any = {}) {
	        return new PoolThemeGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.count = source["count"];
	        this.share_pct = source["share_pct"];
	        this.max_board = source["max_board"];
	        this.amount = source["amount"];
	        this.leader_code = source["leader_code"];
	        this.leader_name = source["leader_name"];
	        this.codes = source["codes"];
	        this.members = this.convertValues(source["members"], PoolStockBrief);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PoolYztOutcome {
	    total: number;
	    limit_up: number;
	    red: number;
	    green: number;
	    limit_down: number;
	    big_loss: number;
	    drop5?: number;
	    limit_or_drop98?: number;
	    avg_pct?: number;
	    red_rate?: number;
	
	    static createFrom(source: any = {}) {
	        return new PoolYztOutcome(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.limit_up = source["limit_up"];
	        this.red = source["red"];
	        this.green = source["green"];
	        this.limit_down = source["limit_down"];
	        this.big_loss = source["big_loss"];
	        this.drop5 = source["drop5"];
	        this.limit_or_drop98 = source["limit_or_drop98"];
	        this.avg_pct = source["avg_pct"];
	        this.red_rate = source["red_rate"];
	    }
	}
	export class PoolFirstSealBuckets {
	    before_0935: number;
	    "0935_1030": number;
	    "1030_1300": number;
	    after_1300: number;
	    unknown: number;
	    known: number;
	
	    static createFrom(source: any = {}) {
	        return new PoolFirstSealBuckets(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.before_0935 = source["before_0935"];
	        this["0935_1030"] = source["0935_1030"];
	        this["1030_1300"] = source["1030_1300"];
	        this.after_1300 = source["after_1300"];
	        this.unknown = source["unknown"];
	        this.known = source["known"];
	    }
	}
	export class PoolSealStructure {
	    unopened: number;
	    re_sealed: number;
	    broken?: number;
	    unknown: number;
	    known: number;
	    one_word_count: number;
	    one_word_names?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PoolSealStructure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.unopened = source["unopened"];
	        this.re_sealed = source["re_sealed"];
	        this.broken = source["broken"];
	        this.unknown = source["unknown"];
	        this.known = source["known"];
	        this.one_word_count = source["one_word_count"];
	        this.one_word_names = source["one_word_names"];
	    }
	}
	export class PoolDerived {
	    seal_structure?: PoolSealStructure;
	    first_seal_buckets?: PoolFirstSealBuckets;
	    yzt_outcome?: PoolYztOutcome;
	    themes?: PoolThemeGroup[];
	    top3_theme_share_pct?: number;
	    theme_missing_count?: number;
	    theme_unavailable?: boolean;
	    industries?: PoolIndustryGroup[];
	    top3_industry_share_pct?: number;
	    industry_missing_count?: number;
	    seal_king?: PoolStockBrief;
	    high_board_stocks?: PoolStockBrief[];
	    promotion_rungs?: PoolPromotionRung[];
	    ladder_themes?: PoolLadderTheme[];
	
	    static createFrom(source: any = {}) {
	        return new PoolDerived(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seal_structure = this.convertValues(source["seal_structure"], PoolSealStructure);
	        this.first_seal_buckets = this.convertValues(source["first_seal_buckets"], PoolFirstSealBuckets);
	        this.yzt_outcome = this.convertValues(source["yzt_outcome"], PoolYztOutcome);
	        this.themes = this.convertValues(source["themes"], PoolThemeGroup);
	        this.top3_theme_share_pct = source["top3_theme_share_pct"];
	        this.theme_missing_count = source["theme_missing_count"];
	        this.theme_unavailable = source["theme_unavailable"];
	        this.industries = this.convertValues(source["industries"], PoolIndustryGroup);
	        this.top3_industry_share_pct = source["top3_industry_share_pct"];
	        this.industry_missing_count = source["industry_missing_count"];
	        this.seal_king = this.convertValues(source["seal_king"], PoolStockBrief);
	        this.high_board_stocks = this.convertValues(source["high_board_stocks"], PoolStockBrief);
	        this.promotion_rungs = this.convertValues(source["promotion_rungs"], PoolPromotionRung);
	        this.ladder_themes = this.convertValues(source["ladder_themes"], PoolLadderTheme);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	export class PoolStock {
	    code: string;
	    name: string;
	    price?: number;
	    change_pct?: number;
	    amount?: number;
	    float_mv?: number;
	    turnover?: number;
	    board_count?: number;
	    prev_board?: number;
	    days?: number;
	    boards?: number;
	    first_seal?: string;
	    last_seal?: string;
	    seal_fund?: number;
	    seal_breaks?: number;
	    limit_price?: number;
	    promoted?: boolean;
	    amplitude?: number;
	    industry?: string;
	    reason?: string;
	    board_type?: string;
	    suc_rate?: number;
	    again?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PoolStock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.price = source["price"];
	        this.change_pct = source["change_pct"];
	        this.amount = source["amount"];
	        this.float_mv = source["float_mv"];
	        this.turnover = source["turnover"];
	        this.board_count = source["board_count"];
	        this.prev_board = source["prev_board"];
	        this.days = source["days"];
	        this.boards = source["boards"];
	        this.first_seal = source["first_seal"];
	        this.last_seal = source["last_seal"];
	        this.seal_fund = source["seal_fund"];
	        this.seal_breaks = source["seal_breaks"];
	        this.limit_price = source["limit_price"];
	        this.promoted = source["promoted"];
	        this.amplitude = source["amplitude"];
	        this.industry = source["industry"];
	        this.reason = source["reason"];
	        this.board_type = source["board_type"];
	        this.suc_rate = source["suc_rate"];
	        this.again = source["again"];
	    }
	}
	export class PromotionRow {
	    prev_board: number;
	    total: number;
	    promoted: number;
	    rate: number;
	    avg_change: number;
	    red_rate: number;
	
	    static createFrom(source: any = {}) {
	        return new PromotionRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prev_board = source["prev_board"];
	        this.total = source["total"];
	        this.promoted = source["promoted"];
	        this.rate = source["rate"];
	        this.avg_change = source["avg_change"];
	        this.red_rate = source["red_rate"];
	    }
	}
	export class PoolSnapshot {
	    requested_date: string;
	    layer?: string;
	    provider?: string;
	    note?: string;
	    date: string;
	    fetched_at: string;
	    counts: PoolCounts;
	    ladder: LadderStep[];
	    promotion: PromotionRow[];
	    derived?: PoolDerived;
	    zt: PoolStock[];
	    zb: PoolStock[];
	    dt: PoolStock[];
	    yzt: PoolStock[];
	    errors?: Record<string, string>;
	    status?: string;
	    issues?: contract.Issue[];
	    basis?: string;
	
	    static createFrom(source: any = {}) {
	        return new PoolSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requested_date = source["requested_date"];
	        this.layer = source["layer"];
	        this.provider = source["provider"];
	        this.note = source["note"];
	        this.date = source["date"];
	        this.fetched_at = source["fetched_at"];
	        this.counts = this.convertValues(source["counts"], PoolCounts);
	        this.ladder = this.convertValues(source["ladder"], LadderStep);
	        this.promotion = this.convertValues(source["promotion"], PromotionRow);
	        this.derived = this.convertValues(source["derived"], PoolDerived);
	        this.zt = this.convertValues(source["zt"], PoolStock);
	        this.zb = this.convertValues(source["zb"], PoolStock);
	        this.dt = this.convertValues(source["dt"], PoolStock);
	        this.yzt = this.convertValues(source["yzt"], PoolStock);
	        this.errors = source["errors"];
	        this.status = source["status"];
	        this.issues = this.convertValues(source["issues"], contract.Issue);
	        this.basis = source["basis"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	

}

export namespace models {
	
	export class AiAssistantMessage {
	    role: string;
	    content: string;
	    reasoning: string;
	    images?: string[];
	    time: string;
	    modelName?: string;
	    toolCalls?: number[];
	    toolResults?: number[];
	    timeline?: number[];
	    steps?: string[];
	    jsonMarkdown?: string;
	
	    static createFrom(source: any = {}) {
	        return new AiAssistantMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	        this.reasoning = source["reasoning"];
	        this.images = source["images"];
	        this.time = source["time"];
	        this.modelName = source["modelName"];
	        this.toolCalls = source["toolCalls"];
	        this.toolResults = source["toolResults"];
	        this.timeline = source["timeline"];
	        this.steps = source["steps"];
	        this.jsonMarkdown = source["jsonMarkdown"];
	    }
	}
	export class AiAssistantSessionMeta {
	    sessionId: string;
	    title: string;
	    updatedAt: string;
	    pinned: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AiAssistantSessionMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.title = source["title"];
	        this.updatedAt = source["updatedAt"];
	        this.pinned = source["pinned"];
	    }
	}
	export class AiAssistantSessionResp {
	    messages: AiAssistantMessage[];
	    sessionId: string;
	
	    static createFrom(source: any = {}) {
	        return new AiAssistantSessionResp(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.messages = this.convertValues(source["messages"], AiAssistantMessage);
	        this.sessionId = source["sessionId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BKFundFlow {
	    id: number;
	    code: string;
	    name: string;
	    netInflow: number;
	    snapTime: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new BKFundFlow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.netInflow = source["netInflow"];
	        this.snapTime = source["snapTime"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BKFundFlowPoint {
	    snapTime: string;
	    netInflow: number;
	
	    static createFrom(source: any = {}) {
	        return new BKFundFlowPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.snapTime = source["snapTime"];
	        this.netInflow = source["netInflow"];
	    }
	}
	export class ConceptFundFlow {
	    id: number;
	    code: string;
	    name: string;
	    netInflow: number;
	    snapTime: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new ConceptFundFlow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.netInflow = source["netInflow"];
	        this.snapTime = source["snapTime"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConceptFundFlowPoint {
	    snapTime: string;
	    netInflow: number;
	
	    static createFrom(source: any = {}) {
	        return new ConceptFundFlowPoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.snapTime = source["snapTime"];
	        this.netInflow = source["netInflow"];
	    }
	}
	export class DailyOperationPlan {
	    id: number;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	    planDate: string;
	    planEndDate: string;
	    stockCode: string;
	    stockName: string;
	    overallJudgment: string;
	    scenarios: string;
	    discipline: string;
	    summary: string;
	    riskWarning: string;
	    status: string;
	    remarks: string;
	    enableAlert: boolean;
	    notifyChannels: string;
	
	    static createFrom(source: any = {}) {
	        return new DailyOperationPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.planDate = source["planDate"];
	        this.planEndDate = source["planEndDate"];
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.overallJudgment = source["overallJudgment"];
	        this.scenarios = source["scenarios"];
	        this.discipline = source["discipline"];
	        this.summary = source["summary"];
	        this.riskWarning = source["riskWarning"];
	        this.status = source["status"];
	        this.remarks = source["remarks"];
	        this.enableAlert = source["enableAlert"];
	        this.notifyChannels = source["notifyChannels"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DailyOperationPlanPageData {
	    list: DailyOperationPlan[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new DailyOperationPlanPageData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], DailyOperationPlan);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DailyOperationPlanQuery {
	    page: number;
	    pageSize: number;
	    stockCode: string;
	    stockName: string;
	    planDate: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new DailyOperationPlanQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.planDate = source["planDate"];
	        this.status = source["status"];
	    }
	}
	export class DailyReview {
	    id: number;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	    reviewDate: string;
	    status: string;
	    summary: string;
	    content: string;
	    aiConfigId: number;
	    sysPromptId: number;
	    triggerType: string;
	    errorMessage: string;
	    // Go type: time
	    generatedAt?: any;
	    durationMs: number;
	    version: number;
	    inputAsOf?: string;
	    inputAsOfNote: string;
	    inputDigest: string;
	    inputContext: string;
	    draftInputContext: string;
	    draft: string;
	    // Go type: time
	    lastProgressAt?: any;
	    draftChars: number;
	
	    static createFrom(source: any = {}) {
	        return new DailyReview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.reviewDate = source["reviewDate"];
	        this.status = source["status"];
	        this.summary = source["summary"];
	        this.content = source["content"];
	        this.aiConfigId = source["aiConfigId"];
	        this.sysPromptId = source["sysPromptId"];
	        this.triggerType = source["triggerType"];
	        this.errorMessage = source["errorMessage"];
	        this.generatedAt = this.convertValues(source["generatedAt"], null);
	        this.durationMs = source["durationMs"];
	        this.version = source["version"];
	        this.inputAsOf = source["inputAsOf"];
	        this.inputAsOfNote = source["inputAsOfNote"];
	        this.inputDigest = source["inputDigest"];
	        this.inputContext = source["inputContext"];
	        this.draftInputContext = source["draftInputContext"];
	        this.draft = source["draft"];
	        this.lastProgressAt = this.convertValues(source["lastProgressAt"], null);
	        this.draftChars = source["draftChars"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DailyReviewPageData {
	    list: DailyReview[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new DailyReviewPageData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], DailyReview);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class JudgmentRecord {
	    id: number;
	    // Go type: time
	    createdAt: any;
	    recordId: string;
	    supersedesId: string;
	    version: number;
	    candidateId: string;
	    sessionId: string;
	    requestId: string;
	    target: string;
	    targetName: string;
	    thesis: string;
	    invalidation: string;
	    propositionKind: string;
	    proposition: string;
	    threshold: number;
	    p: number;
	    asOf: string;
	    settleDate: string;
	    evidenceRefs: string;
	    contentSha256: string;
	
	    static createFrom(source: any = {}) {
	        return new JudgmentRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.recordId = source["recordId"];
	        this.supersedesId = source["supersedesId"];
	        this.version = source["version"];
	        this.candidateId = source["candidateId"];
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.target = source["target"];
	        this.targetName = source["targetName"];
	        this.thesis = source["thesis"];
	        this.invalidation = source["invalidation"];
	        this.propositionKind = source["propositionKind"];
	        this.proposition = source["proposition"];
	        this.threshold = source["threshold"];
	        this.p = source["p"];
	        this.asOf = source["asOf"];
	        this.settleDate = source["settleDate"];
	        this.evidenceRefs = source["evidenceRefs"];
	        this.contentSha256 = source["contentSha256"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class JudgmentSettlement {
	    id: number;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	    recordId: string;
	    settleDate: string;
	    outcome: string;
	    observed: string;
	    reason: string;
	    brier?: number;
	    dataAsOf: string;
	    dataProvider: string;
	    // Go type: time
	    evaluatedAt?: any;
	
	    static createFrom(source: any = {}) {
	        return new JudgmentSettlement(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.recordId = source["recordId"];
	        this.settleDate = source["settleDate"];
	        this.outcome = source["outcome"];
	        this.observed = source["observed"];
	        this.reason = source["reason"];
	        this.brier = source["brier"];
	        this.dataAsOf = source["dataAsOf"];
	        this.dataProvider = source["dataProvider"];
	        this.evaluatedAt = this.convertValues(source["evaluatedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LhbDeptCrossActivity {
	    operateDeptName: string;
	    seatType: string;
	    hotMoneyName?: string;
	    stockCount: number;
	    buyStockCount: number;
	    sellStockCount: number;
	    isTwoWay: boolean;
	    totalBuy: number;
	    totalSell: number;
	    net: number;
	    stocks: LhbHotMoneyStockAction[];
	
	    static createFrom(source: any = {}) {
	        return new LhbDeptCrossActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operateDeptName = source["operateDeptName"];
	        this.seatType = source["seatType"];
	        this.hotMoneyName = source["hotMoneyName"];
	        this.stockCount = source["stockCount"];
	        this.buyStockCount = source["buyStockCount"];
	        this.sellStockCount = source["sellStockCount"];
	        this.isTwoWay = source["isTwoWay"];
	        this.totalBuy = source["totalBuy"];
	        this.totalSell = source["totalSell"];
	        this.net = source["net"];
	        this.stocks = this.convertValues(source["stocks"], LhbHotMoneyStockAction);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LhbInstitutionStockAction {
	    stockCode: string;
	    stockName: string;
	    changeRate: number;
	    buyCount: number;
	    sellCount: number;
	    buy: number;
	    sell: number;
	    net: number;
	
	    static createFrom(source: any = {}) {
	        return new LhbInstitutionStockAction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.changeRate = source["changeRate"];
	        this.buyCount = source["buyCount"];
	        this.sellCount = source["sellCount"];
	        this.buy = source["buy"];
	        this.sell = source["sell"];
	        this.net = source["net"];
	    }
	}
	export class LhbHotMoneyStockAction {
	    stockCode: string;
	    stockName: string;
	    changeRate: number;
	    closePrice: number;
	    buy: number;
	    sell: number;
	    net: number;
	
	    static createFrom(source: any = {}) {
	        return new LhbHotMoneyStockAction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.changeRate = source["changeRate"];
	        this.closePrice = source["closePrice"];
	        this.buy = source["buy"];
	        this.sell = source["sell"];
	        this.net = source["net"];
	    }
	}
	export class LhbHotMoneyActivity {
	    hotMoneyName: string;
	    tier: string;
	    style: string;
	    riskLevel: string;
	    totalBuy: number;
	    totalSell: number;
	    stocks: LhbHotMoneyStockAction[];
	
	    static createFrom(source: any = {}) {
	        return new LhbHotMoneyActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hotMoneyName = source["hotMoneyName"];
	        this.tier = source["tier"];
	        this.style = source["style"];
	        this.riskLevel = source["riskLevel"];
	        this.totalBuy = source["totalBuy"];
	        this.totalSell = source["totalSell"];
	        this.stocks = this.convertValues(source["stocks"], LhbHotMoneyStockAction);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LhbDailySummary {
	    date: string;
	    stockCount: number;
	    hotMoneyActivities: LhbHotMoneyActivity[];
	    institutionActions: LhbInstitutionStockAction[];
	    deptCrossActivities?: LhbDeptCrossActivity[];
	
	    static createFrom(source: any = {}) {
	        return new LhbDailySummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.stockCount = source["stockCount"];
	        this.hotMoneyActivities = this.convertValues(source["hotMoneyActivities"], LhbHotMoneyActivity);
	        this.institutionActions = this.convertValues(source["institutionActions"], LhbInstitutionStockAction);
	        this.deptCrossActivities = this.convertValues(source["deptCrossActivities"], LhbDeptCrossActivity);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class LhbSeatItem {
	    operateDeptName: string;
	    buy: number;
	    sell: number;
	    net: number;
	    buyRatio: number;
	    sellRatio: number;
	    seatType: string;
	    hotMoneyName: string;
	    tier: string;
	    style: string;
	    riskLevel: string;
	
	    static createFrom(source: any = {}) {
	        return new LhbSeatItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operateDeptName = source["operateDeptName"];
	        this.buy = source["buy"];
	        this.sell = source["sell"];
	        this.net = source["net"];
	        this.buyRatio = source["buyRatio"];
	        this.sellRatio = source["sellRatio"];
	        this.seatType = source["seatType"];
	        this.hotMoneyName = source["hotMoneyName"];
	        this.tier = source["tier"];
	        this.style = source["style"];
	        this.riskLevel = source["riskLevel"];
	    }
	}
	export class LhbSeatDetailData {
	    stockCode: string;
	    tradeDate: string;
	    explanation: string;
	    changeRate: number;
	    closePrice: number;
	    accumAmount: number;
	    buySeats: LhbSeatItem[];
	    sellSeats: LhbSeatItem[];
	
	    static createFrom(source: any = {}) {
	        return new LhbSeatDetailData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stockCode = source["stockCode"];
	        this.tradeDate = source["tradeDate"];
	        this.explanation = source["explanation"];
	        this.changeRate = source["changeRate"];
	        this.closePrice = source["closePrice"];
	        this.accumAmount = source["accumAmount"];
	        this.buySeats = this.convertValues(source["buySeats"], LhbSeatItem);
	        this.sellSeats = this.convertValues(source["sellSeats"], LhbSeatItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class MorningStrategy {
	    id: number;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	    strategyDate: string;
	    status: string;
	    summary: string;
	    content: string;
	    aiConfigId: number;
	    sysPromptId: number;
	    triggerType: string;
	    errorMessage: string;
	    // Go type: time
	    generatedAt?: any;
	    durationMs: number;
	    version: number;
	    inputAsOf?: string;
	    inputAsOfNote: string;
	    inputDigest: string;
	    inputContext: string;
	    draftInputContext: string;
	    draft: string;
	    // Go type: time
	    lastProgressAt?: any;
	    draftChars: number;
	
	    static createFrom(source: any = {}) {
	        return new MorningStrategy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.strategyDate = source["strategyDate"];
	        this.status = source["status"];
	        this.summary = source["summary"];
	        this.content = source["content"];
	        this.aiConfigId = source["aiConfigId"];
	        this.sysPromptId = source["sysPromptId"];
	        this.triggerType = source["triggerType"];
	        this.errorMessage = source["errorMessage"];
	        this.generatedAt = this.convertValues(source["generatedAt"], null);
	        this.durationMs = source["durationMs"];
	        this.version = source["version"];
	        this.inputAsOf = source["inputAsOf"];
	        this.inputAsOfNote = source["inputAsOfNote"];
	        this.inputDigest = source["inputDigest"];
	        this.inputContext = source["inputContext"];
	        this.draftInputContext = source["draftInputContext"];
	        this.draft = source["draft"];
	        this.lastProgressAt = this.convertValues(source["lastProgressAt"], null);
	        this.draftChars = source["draftChars"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MorningStrategyPageData {
	    list: MorningStrategy[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new MorningStrategyPageData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], MorningStrategy);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockChangeHistory {
	    id: number;
	    changeTime: string;
	    changeDate: string;
	    stockCode: string;
	    stockName: string;
	    market: number;
	    changeType: number;
	    typeName: string;
	    volume: number;
	    price: number;
	    changeRate: number;
	    amount: number;
	    industry: string;
	    concept: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new StockChangeHistory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.changeTime = source["changeTime"];
	        this.changeDate = source["changeDate"];
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.market = source["market"];
	        this.changeType = source["changeType"];
	        this.typeName = source["typeName"];
	        this.volume = source["volume"];
	        this.price = source["price"];
	        this.changeRate = source["changeRate"];
	        this.amount = source["amount"];
	        this.industry = source["industry"];
	        this.concept = source["concept"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockChangeHistoryPageData {
	    list: StockChangeHistory[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new StockChangeHistoryPageData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], StockChangeHistory);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockChangeHistoryQuery {
	    stockCode: string;
	    stockName: string;
	    changeType: number;
	    changeTypes: number[];
	    typeName: string;
	    startDate: string;
	    endDate: string;
	    startTime: string;
	    endTime: string;
	    minVolume: number;
	    minAmount: number;
	    minChangeRate: number;
	    maxChangeRate: number;
	    industry: string;
	    concept: string;
	    page: number;
	    pageSize: number;
	
	    static createFrom(source: any = {}) {
	        return new StockChangeHistoryQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stockCode = source["stockCode"];
	        this.stockName = source["stockName"];
	        this.changeType = source["changeType"];
	        this.changeTypes = source["changeTypes"];
	        this.typeName = source["typeName"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.startTime = source["startTime"];
	        this.endTime = source["endTime"];
	        this.minVolume = source["minVolume"];
	        this.minAmount = source["minAmount"];
	        this.minChangeRate = source["minChangeRate"];
	        this.maxChangeRate = source["maxChangeRate"];
	        this.industry = source["industry"];
	        this.concept = source["concept"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	    }
	}
	export class TelegraphTags {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    tagId: number;
	    telegraphId: number;
	
	    static createFrom(source: any = {}) {
	        return new TelegraphTags(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.tagId = source["tagId"];
	        this.telegraphId = source["telegraphId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Telegraph {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    time: string;
	    // Go type: time
	    dataTime?: any;
	    title: string;
	    content: string;
	    subjects: string[];
	    stocks: string[];
	    isRed: boolean;
	    url: string;
	    source: string;
	    sourceId?: string;
	    bodyStatus: string;
	    tags: TelegraphTags[];
	
	    static createFrom(source: any = {}) {
	        return new Telegraph(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.time = source["time"];
	        this.dataTime = this.convertValues(source["dataTime"], null);
	        this.title = source["title"];
	        this.content = source["content"];
	        this.subjects = source["subjects"];
	        this.stocks = source["stocks"];
	        this.isRed = source["isRed"];
	        this.url = source["url"];
	        this.source = source["source"];
	        this.sourceId = source["sourceId"];
	        this.bodyStatus = source["bodyStatus"];
	        this.tags = this.convertValues(source["tags"], TelegraphTags);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class VersionInfo {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    version: string;
	    content: string;
	    icon: string;
	    buildTimeStamp: number;
	    officialStatement: string;
	    customBuild: boolean;
	    IsDel: number;
	
	    static createFrom(source: any = {}) {
	        return new VersionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.version = source["version"];
	        this.content = source["content"];
	        this.icon = source["icon"];
	        this.buildTimeStamp = source["buildTimeStamp"];
	        this.officialStatement = source["officialStatement"];
	        this.customBuild = source["customBuild"];
	        this.IsDel = source["IsDel"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace schema {
	
	export class ChatMessageAudioURL {
	    url?: string;
	    uri?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessageAudioURL(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.uri = source["uri"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class ChatMessageFileURL {
	    url?: string;
	    uri?: string;
	    mime_type?: string;
	    name?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessageFileURL(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.uri = source["uri"];
	        this.mime_type = source["mime_type"];
	        this.name = source["name"];
	        this.extra = source["extra"];
	    }
	}
	export class ChatMessageImageURL {
	    url?: string;
	    uri?: string;
	    detail?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessageImageURL(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.uri = source["uri"];
	        this.detail = source["detail"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class ChatMessageVideoURL {
	    url?: string;
	    uri?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessageVideoURL(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.uri = source["uri"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class ChatMessagePart {
	    type?: string;
	    text?: string;
	    image_url?: ChatMessageImageURL;
	    audio_url?: ChatMessageAudioURL;
	    video_url?: ChatMessageVideoURL;
	    file_url?: ChatMessageFileURL;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessagePart(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.text = source["text"];
	        this.image_url = this.convertValues(source["image_url"], ChatMessageImageURL);
	        this.audio_url = this.convertValues(source["audio_url"], ChatMessageAudioURL);
	        this.video_url = this.convertValues(source["video_url"], ChatMessageVideoURL);
	        this.file_url = this.convertValues(source["file_url"], ChatMessageFileURL);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class CompletionTokensDetails {
	    reasoning_tokens?: number;
	
	    static createFrom(source: any = {}) {
	        return new CompletionTokensDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reasoning_tokens = source["reasoning_tokens"];
	    }
	}
	export class FunctionCall {
	    name?: string;
	    arguments?: string;
	
	    static createFrom(source: any = {}) {
	        return new FunctionCall(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.arguments = source["arguments"];
	    }
	}
	export class TopLogProb {
	    token: string;
	    logprob: number;
	    bytes?: number[];
	
	    static createFrom(source: any = {}) {
	        return new TopLogProb(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.logprob = source["logprob"];
	        this.bytes = source["bytes"];
	    }
	}
	export class LogProb {
	    token: string;
	    logprob: number;
	    bytes?: number[];
	    top_logprobs: TopLogProb[];
	
	    static createFrom(source: any = {}) {
	        return new LogProb(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.logprob = source["logprob"];
	        this.bytes = source["bytes"];
	        this.top_logprobs = this.convertValues(source["top_logprobs"], TopLogProb);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LogProbs {
	    content: LogProb[];
	
	    static createFrom(source: any = {}) {
	        return new LogProbs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.content = this.convertValues(source["content"], LogProb);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PromptTokenDetails {
	    cached_tokens: number;
	    cache_write_tokens: number;
	
	    static createFrom(source: any = {}) {
	        return new PromptTokenDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cached_tokens = source["cached_tokens"];
	        this.cache_write_tokens = source["cache_write_tokens"];
	    }
	}
	export class TokenUsage {
	    prompt_tokens: number;
	    prompt_token_details: PromptTokenDetails;
	    completion_tokens: number;
	    total_tokens: number;
	    completion_token_details: CompletionTokensDetails;
	
	    static createFrom(source: any = {}) {
	        return new TokenUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prompt_tokens = source["prompt_tokens"];
	        this.prompt_token_details = this.convertValues(source["prompt_token_details"], PromptTokenDetails);
	        this.completion_tokens = source["completion_tokens"];
	        this.total_tokens = source["total_tokens"];
	        this.completion_token_details = this.convertValues(source["completion_token_details"], CompletionTokensDetails);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ResponseMeta {
	    finish_reason?: string;
	    usage?: TokenUsage;
	    logprobs?: LogProbs;
	
	    static createFrom(source: any = {}) {
	        return new ResponseMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.finish_reason = source["finish_reason"];
	        this.usage = this.convertValues(source["usage"], TokenUsage);
	        this.logprobs = this.convertValues(source["logprobs"], LogProbs);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ToolCall {
	    index?: number;
	    id: string;
	    type: string;
	    function: FunctionCall;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ToolCall(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.id = source["id"];
	        this.type = source["type"];
	        this.function = this.convertValues(source["function"], FunctionCall);
	        this.extra = source["extra"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MessageOutputReasoning {
	    text?: string;
	    signature?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageOutputReasoning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.signature = source["signature"];
	    }
	}
	export class MessageOutputVideo {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageOutputVideo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class MessageOutputAudio {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageOutputAudio(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class MessageOutputImage {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageOutputImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class MessageOutputPart {
	    type: string;
	    text?: string;
	    image?: MessageOutputImage;
	    audio?: MessageOutputAudio;
	    video?: MessageOutputVideo;
	    reasoning?: MessageOutputReasoning;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageOutputPart(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.text = source["text"];
	        this.image = this.convertValues(source["image"], MessageOutputImage);
	        this.audio = this.convertValues(source["audio"], MessageOutputAudio);
	        this.video = this.convertValues(source["video"], MessageOutputVideo);
	        this.reasoning = this.convertValues(source["reasoning"], MessageOutputReasoning);
	        this.extra = source["extra"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ToolInfo {
	    Name: string;
	    Desc: string;
	    Extra: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ToolInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Desc = source["Desc"];
	        this.Extra = source["Extra"];
	    }
	}
	export class ToolSearchResult {
	    Tools: ToolInfo[];
	
	    static createFrom(source: any = {}) {
	        return new ToolSearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Tools = this.convertValues(source["Tools"], ToolInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MessageInputFile {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	    name?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageInputFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	        this.name = source["name"];
	    }
	}
	export class MessageInputVideo {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageInputVideo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class MessageInputAudio {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageInputAudio(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	    }
	}
	export class MessageInputImage {
	    url?: string;
	    base64data?: string;
	    mime_type?: string;
	    extra?: Record<string, any>;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageInputImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.base64data = source["base64data"];
	        this.mime_type = source["mime_type"];
	        this.extra = source["extra"];
	        this.detail = source["detail"];
	    }
	}
	export class MessageInputPart {
	    type: string;
	    text?: string;
	    image?: MessageInputImage;
	    audio?: MessageInputAudio;
	    video?: MessageInputVideo;
	    file?: MessageInputFile;
	    tool_search_result?: ToolSearchResult;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new MessageInputPart(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.text = source["text"];
	        this.image = this.convertValues(source["image"], MessageInputImage);
	        this.audio = this.convertValues(source["audio"], MessageInputAudio);
	        this.video = this.convertValues(source["video"], MessageInputVideo);
	        this.file = this.convertValues(source["file"], MessageInputFile);
	        this.tool_search_result = this.convertValues(source["tool_search_result"], ToolSearchResult);
	        this.extra = source["extra"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Message {
	    role: string;
	    content: string;
	    multi_content?: ChatMessagePart[];
	    user_input_multi_content?: MessageInputPart[];
	    assistant_output_multi_content?: MessageOutputPart[];
	    name?: string;
	    tool_calls?: ToolCall[];
	    tool_call_id?: string;
	    tool_name?: string;
	    response_meta?: ResponseMeta;
	    reasoning_content?: string;
	    extra?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	        this.multi_content = this.convertValues(source["multi_content"], ChatMessagePart);
	        this.user_input_multi_content = this.convertValues(source["user_input_multi_content"], MessageInputPart);
	        this.assistant_output_multi_content = this.convertValues(source["assistant_output_multi_content"], MessageOutputPart);
	        this.name = source["name"];
	        this.tool_calls = this.convertValues(source["tool_calls"], ToolCall);
	        this.tool_call_id = source["tool_call_id"];
	        this.tool_name = source["tool_name"];
	        this.response_meta = this.convertValues(source["response_meta"], ResponseMeta);
	        this.reasoning_content = source["reasoning_content"];
	        this.extra = source["extra"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	
	
	
	
	
	export class MessageStreamingMeta {
	    index?: number;
	
	    static createFrom(source: any = {}) {
	        return new MessageStreamingMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	    }
	}
	
	
	
	
	
	

}

export namespace screener {
	
	export class BlockParamDef {
	    key: string;
	    label: string;
	    default: number;
	    min: number;
	    max: number;
	    step?: number;
	    unit?: string;
	    integer?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BlockParamDef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.default = source["default"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.step = source["step"];
	        this.unit = source["unit"];
	        this.integer = source["integer"];
	    }
	}
	export class CompiledBlockPreview {
	    ruleId: string;
	    blockId: string;
	    summary: string;
	    expr: string;
	
	    static createFrom(source: any = {}) {
	        return new CompiledBlockPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ruleId = source["ruleId"];
	        this.blockId = source["blockId"];
	        this.summary = source["summary"];
	        this.expr = source["expr"];
	    }
	}
	export class CondColorRule {
	    condition: string;
	    color: string;
	    legend: string;
	
	    static createFrom(source: any = {}) {
	        return new CondColorRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.condition = source["condition"];
	        this.color = source["color"];
	        this.legend = source["legend"];
	    }
	}
	export class CustomIndicatorOutput {
	    key: string;
	    label: string;
	    expression: string;
	    type: string;
	    color?: string;
	    rules?: CondColorRule[];
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorOutput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.expression = source["expression"];
	        this.type = source["type"];
	        this.color = source["color"];
	        this.rules = this.convertValues(source["rules"], CondColorRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomIndicatorSeriesResult {
	    key: string;
	    label: string;
	    type: string;
	    color?: string;
	    values: number[];
	    colors?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorSeriesResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.type = source["type"];
	        this.color = source["color"];
	        this.values = source["values"];
	        this.colors = source["colors"];
	    }
	}
	export class LegendNote {
	    label: string;
	    tone?: string;
	    meaning: string;
	
	    static createFrom(source: any = {}) {
	        return new LegendNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.tone = source["tone"];
	        this.meaning = source["meaning"];
	    }
	}
	export class TermGlossary {
	    origin?: string;
	    summary: string;
	    formulaHint?: string;
	    legendGuide?: LegendNote[];
	    caveat?: string;
	
	    static createFrom(source: any = {}) {
	        return new TermGlossary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.origin = source["origin"];
	        this.summary = source["summary"];
	        this.formulaHint = source["formulaHint"];
	        this.legendGuide = this.convertValues(source["legendGuide"], LegendNote);
	        this.caveat = source["caveat"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomIndicatorVar {
	    key: string;
	    expression: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorVar(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.expression = source["expression"];
	    }
	}
	export class CustomIndicatorSpec {
	    id: string;
	    name: string;
	    abbr: string;
	    kind: string;
	    vars?: CustomIndicatorVar[];
	    outputs: CustomIndicatorOutput[];
	    glossary: TermGlossary;
	    rawFormula?: string;
	    createdAt?: string;
	    updatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.abbr = source["abbr"];
	        this.kind = source["kind"];
	        this.vars = this.convertValues(source["vars"], CustomIndicatorVar);
	        this.outputs = this.convertValues(source["outputs"], CustomIndicatorOutput);
	        this.glossary = this.convertValues(source["glossary"], TermGlossary);
	        this.rawFormula = source["rawFormula"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomIndicatorValidation {
	    valid: boolean;
	    errors?: string[];
	    warnings?: string[];
	    minBars: number;
	    references?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CustomIndicatorValidation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.valid = source["valid"];
	        this.errors = source["errors"];
	        this.warnings = source["warnings"];
	        this.minBars = source["minBars"];
	        this.references = source["references"];
	    }
	}
	
	export class DynamicBoardEvent {
	    id: string;
	    boardId: string;
	    boardName: string;
	    kind: string;
	    code: string;
	    name: string;
	    tradeDate: string;
	    at: string;
	    price?: number;
	    changePct?: number;
	    hitReasons?: string[];
	    settled?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.boardId = source["boardId"];
	        this.boardName = source["boardName"];
	        this.kind = source["kind"];
	        this.code = source["code"];
	        this.name = source["name"];
	        this.tradeDate = source["tradeDate"];
	        this.at = source["at"];
	        this.price = source["price"];
	        this.changePct = source["changePct"];
	        this.hitReasons = source["hitReasons"];
	        this.settled = source["settled"];
	    }
	}
	export class DynamicBoardMember {
	    code: string;
	    name: string;
	    enteredAt: string;
	    enterDate: string;
	    enterPrice?: number;
	    lastPrice?: number;
	    changePct?: number;
	    hitReasons?: string[];
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardMember(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.enteredAt = source["enteredAt"];
	        this.enterDate = source["enterDate"];
	        this.enterPrice = source["enterPrice"];
	        this.lastPrice = source["lastPrice"];
	        this.changePct = source["changePct"];
	        this.hitReasons = source["hitReasons"];
	    }
	}
	export class DynamicBoardState {
	    boardId: string;
	    boardName: string;
	    specHash: string;
	    baselineSpecHash?: string;
	    lastAppliedAsOf?: string;
	    lastTargetDate?: string;
	    lastEvalAt?: string;
	    lastDataStatus?: string;
	    lastSettledDate?: string;
	    settledSpecHash?: string;
	    members: Record<string, DynamicBoardMember>;
	    recentEvents?: DynamicBoardEvent[];
	
	    static createFrom(source: any = {}) {
	        return new DynamicBoardState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.boardId = source["boardId"];
	        this.boardName = source["boardName"];
	        this.specHash = source["specHash"];
	        this.baselineSpecHash = source["baselineSpecHash"];
	        this.lastAppliedAsOf = source["lastAppliedAsOf"];
	        this.lastTargetDate = source["lastTargetDate"];
	        this.lastEvalAt = source["lastEvalAt"];
	        this.lastDataStatus = source["lastDataStatus"];
	        this.lastSettledDate = source["lastSettledDate"];
	        this.settledSpecHash = source["settledSpecHash"];
	        this.members = this.convertValues(source["members"], DynamicBoardMember, true);
	        this.recentEvents = this.convertValues(source["recentEvents"], DynamicBoardEvent);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EvalCustomIndicatorResult {
	    id: string;
	    name: string;
	    abbr: string;
	    kind: string;
	    series: CustomIndicatorSeriesResult[];
	    minBars: number;
	    errors?: string[];
	    warnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new EvalCustomIndicatorResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.abbr = source["abbr"];
	        this.kind = source["kind"];
	        this.series = this.convertValues(source["series"], CustomIndicatorSeriesResult);
	        this.minBars = source["minBars"];
	        this.errors = source["errors"];
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FieldBucket {
	    label: string;
	    op: string;
	    value?: any;
	    value2?: any;
	
	    static createFrom(source: any = {}) {
	        return new FieldBucket(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.op = source["op"];
	        this.value = source["value"];
	        this.value2 = source["value2"];
	    }
	}
	export class FieldDef {
	    id: string;
	    label: string;
	    domain: string;
	    category: string;
	    kind: string;
	    unit?: string;
	    scaleHint?: string;
	    ops: string[];
	    enumOptions?: string[];
	    presets?: FieldBucket[];
	    cadence: string;
	    historyMode: string;
	    dataset: string;
	    exprIdent?: string;
	    status: string;
	    layer: string;
	    chartOverlay?: string;
	    chartPane?: string;
	    glossary?: TermGlossary;
	    histogram?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FieldDef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.domain = source["domain"];
	        this.category = source["category"];
	        this.kind = source["kind"];
	        this.unit = source["unit"];
	        this.scaleHint = source["scaleHint"];
	        this.ops = source["ops"];
	        this.enumOptions = source["enumOptions"];
	        this.presets = this.convertValues(source["presets"], FieldBucket);
	        this.cadence = source["cadence"];
	        this.historyMode = source["historyMode"];
	        this.dataset = source["dataset"];
	        this.exprIdent = source["exprIdent"];
	        this.status = source["status"];
	        this.layer = source["layer"];
	        this.chartOverlay = source["chartOverlay"];
	        this.chartPane = source["chartPane"];
	        this.glossary = this.convertValues(source["glossary"], TermGlossary);
	        this.histogram = source["histogram"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KeyBarRef {
	    date: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new KeyBarRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.label = source["label"];
	    }
	}
	export class HitEvidence {
	    ruleId?: string;
	    expr?: string;
	    summary: string;
	    signalDate?: string;
	    triggerDate?: string;
	    triggerBar?: number;
	    keyBars?: KeyBarRef[];
	    values?: string[];
	
	    static createFrom(source: any = {}) {
	        return new HitEvidence(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ruleId = source["ruleId"];
	        this.expr = source["expr"];
	        this.summary = source["summary"];
	        this.signalDate = source["signalDate"];
	        this.triggerDate = source["triggerDate"];
	        this.triggerBar = source["triggerBar"];
	        this.keyBars = this.convertValues(source["keyBars"], KeyBarRef);
	        this.values = source["values"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class IndicatorGlossaryEntry {
	    id: string;
	    abbr: string;
	    name: string;
	    kind: string;
	    category: string;
	    glossary: TermGlossary;
	    subTerms?: Record<string, TermGlossary>;
	
	    static createFrom(source: any = {}) {
	        return new IndicatorGlossaryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.abbr = source["abbr"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.category = source["category"];
	        this.glossary = this.convertValues(source["glossary"], TermGlossary);
	        this.subTerms = this.convertValues(source["subTerms"], TermGlossary, true);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class PatternBlock {
	    id: string;
	    name: string;
	    category: string;
	    description: string;
	    params?: BlockParamDef[];
	    chartOverlay?: string;
	    chartPane?: string;
	    glossary?: TermGlossary;
	    historyMode: string;
	    defaultExpr: string;
	
	    static createFrom(source: any = {}) {
	        return new PatternBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.category = source["category"];
	        this.description = source["description"];
	        this.params = this.convertValues(source["params"], BlockParamDef);
	        this.chartOverlay = source["chartOverlay"];
	        this.chartPane = source["chartPane"];
	        this.glossary = this.convertValues(source["glossary"], TermGlossary);
	        this.historyMode = source["historyMode"];
	        this.defaultExpr = source["defaultExpr"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class QuoteWindowSummary {
	    ytd?: number;
	    ytdAnchorDate: string;
	    windowBars: number;
	    windowTargetBars: number;
	    windowComplete: boolean;
	    windowLow?: number;
	    windowHigh?: number;
	    windowPosPct?: number;
	    distFromHighPct?: number;
	    perf1w?: number;
	    perf1m?: number;
	    perf3m?: number;
	    perf6m?: number;
	    perf1y?: number;
	    avgVol?: number;
	    volRatio?: number;
	    prevClose?: number;
	    changeVal?: number;
	    dayLow?: number;
	    dayHigh?: number;
	    dayPosPct?: number;
	
	    static createFrom(source: any = {}) {
	        return new QuoteWindowSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ytd = source["ytd"];
	        this.ytdAnchorDate = source["ytdAnchorDate"];
	        this.windowBars = source["windowBars"];
	        this.windowTargetBars = source["windowTargetBars"];
	        this.windowComplete = source["windowComplete"];
	        this.windowLow = source["windowLow"];
	        this.windowHigh = source["windowHigh"];
	        this.windowPosPct = source["windowPosPct"];
	        this.distFromHighPct = source["distFromHighPct"];
	        this.perf1w = source["perf1w"];
	        this.perf1m = source["perf1m"];
	        this.perf3m = source["perf3m"];
	        this.perf6m = source["perf6m"];
	        this.perf1y = source["perf1y"];
	        this.avgVol = source["avgVol"];
	        this.volRatio = source["volRatio"];
	        this.prevClose = source["prevClose"];
	        this.changeVal = source["changeVal"];
	        this.dayLow = source["dayLow"];
	        this.dayHigh = source["dayHigh"];
	        this.dayPosPct = source["dayPosPct"];
	    }
	}
	export class ScreenerUnknownItem {
	    code: string;
	    name: string;
	    stage: string;
	    field?: string;
	    fieldLabel?: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ScreenerUnknownItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.stage = source["stage"];
	        this.field = source["field"];
	        this.fieldLabel = source["fieldLabel"];
	        this.reason = source["reason"];
	    }
	}
	export class RuleFunnelStat {
	    id: string;
	    groupId?: string;
	    groupLogic?: string;
	    parentId?: string;
	    depth: number;
	    nodeKind?: string;
	    kind: string;
	    field?: string;
	    label: string;
	    beforeCount: number;
	    passCount: number;
	    missCount: number;
	    unknownCount?: number;
	    unknownSamples?: ScreenerUnknownItem[];
	    afterCount: number;
	    standaloneHit: number;
	
	    static createFrom(source: any = {}) {
	        return new RuleFunnelStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.groupId = source["groupId"];
	        this.groupLogic = source["groupLogic"];
	        this.parentId = source["parentId"];
	        this.depth = source["depth"];
	        this.nodeKind = source["nodeKind"];
	        this.kind = source["kind"];
	        this.field = source["field"];
	        this.label = source["label"];
	        this.beforeCount = source["beforeCount"];
	        this.passCount = source["passCount"];
	        this.missCount = source["missCount"];
	        this.unknownCount = source["unknownCount"];
	        this.unknownSamples = this.convertValues(source["unknownSamples"], ScreenerUnknownItem);
	        this.afterCount = source["afterCount"];
	        this.standaloneHit = source["standaloneHit"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenExclusions {
	    excludeSt?: boolean;
	    excludeSuspended?: boolean;
	    excludeNewDays?: number;
	    excludeBoards?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenExclusions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.excludeSt = source["excludeSt"];
	        this.excludeSuspended = source["excludeSuspended"];
	        this.excludeNewDays = source["excludeNewDays"];
	        this.excludeBoards = source["excludeBoards"];
	    }
	}
	export class ScreenRule {
	    id: string;
	    field: string;
	    op: string;
	    value?: any;
	    value2?: any;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScreenRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.field = source["field"];
	        this.op = source["op"];
	        this.value = source["value"];
	        this.value2 = source["value2"];
	        this.enabled = source["enabled"];
	    }
	}
	export class ScreenRuleGroup {
	    id: string;
	    name?: string;
	    logic: string;
	    enabled: boolean;
	    rules: ScreenRule[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenRuleGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.logic = source["logic"];
	        this.enabled = source["enabled"];
	        this.rules = this.convertValues(source["rules"], ScreenRule);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenRuleNode {
	    id: string;
	    kind: string;
	    name?: string;
	    enabled: boolean;
	    rule?: ScreenRule;
	    children?: ScreenRuleNode[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenRuleNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.enabled = source["enabled"];
	        this.rule = this.convertValues(source["rule"], ScreenRule);
	        this.children = this.convertValues(source["children"], ScreenRuleNode);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenScope {
	    kind: string;
	    value?: string;
	    codes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenScope(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.codes = source["codes"];
	    }
	}
	export class ScreenSpec {
	    id: string;
	    name: string;
	    description?: string;
	    scope: ScreenScope;
	    mode?: string;
	    excludeSt: boolean;
	    exclude?: ScreenExclusions;
	    rules: ScreenRule[];
	    ruleGroups?: ScreenRuleGroup[];
	    where?: ScreenRuleNode;
	    sortBy?: string;
	    sortExpr?: string;
	    sortDir?: string;
	    groupBy?: string;
	    limit?: number;
	    pinnedGroupId?: number;
	    builtIn?: boolean;
	    updatedAt?: string;
	    forceRefresh?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScreenSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.scope = this.convertValues(source["scope"], ScreenScope);
	        this.mode = source["mode"];
	        this.excludeSt = source["excludeSt"];
	        this.exclude = this.convertValues(source["exclude"], ScreenExclusions);
	        this.rules = this.convertValues(source["rules"], ScreenRule);
	        this.ruleGroups = this.convertValues(source["ruleGroups"], ScreenRuleGroup);
	        this.where = this.convertValues(source["where"], ScreenRuleNode);
	        this.sortBy = source["sortBy"];
	        this.sortExpr = source["sortExpr"];
	        this.sortDir = source["sortDir"];
	        this.groupBy = source["groupBy"];
	        this.limit = source["limit"];
	        this.pinnedGroupId = source["pinnedGroupId"];
	        this.builtIn = source["builtIn"];
	        this.updatedAt = source["updatedAt"];
	        this.forceRefresh = source["forceRefresh"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenSpecDraftValidation {
	    valid: boolean;
	    errors?: string[];
	    warnings?: string[];
	    normalized: ScreenSpec;
	    summary: string;
	    compiledBlocks?: CompiledBlockPreview[];
	    compiledExprs?: string[];
	    requiredBars: number;
	    requiredDatasets?: string[];
	    historyCompatible: boolean;
	    historyBlockers?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenSpecDraftValidation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.valid = source["valid"];
	        this.errors = source["errors"];
	        this.warnings = source["warnings"];
	        this.normalized = this.convertValues(source["normalized"], ScreenSpec);
	        this.summary = source["summary"];
	        this.compiledBlocks = this.convertValues(source["compiledBlocks"], CompiledBlockPreview);
	        this.compiledExprs = source["compiledExprs"];
	        this.requiredBars = source["requiredBars"];
	        this.requiredDatasets = source["requiredDatasets"];
	        this.historyCompatible = source["historyCompatible"];
	        this.historyBlockers = source["historyBlockers"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScreenerGroupAggregate {
	    key: string;
	    label: string;
	    count: number;
	    sharePct: number;
	    avgChangePct?: number;
	    medianChangePct?: number;
	    upCount: number;
	    downCount: number;
	    flatCount: number;
	    limitUpCount: number;
	    totalAmount: number;
	    leaderCode?: string;
	    leaderName?: string;
	    leaderChangePct?: number;
	    sampleCodes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ScreenerGroupAggregate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.count = source["count"];
	        this.sharePct = source["sharePct"];
	        this.avgChangePct = source["avgChangePct"];
	        this.medianChangePct = source["medianChangePct"];
	        this.upCount = source["upCount"];
	        this.downCount = source["downCount"];
	        this.flatCount = source["flatCount"];
	        this.limitUpCount = source["limitUpCount"];
	        this.totalAmount = source["totalAmount"];
	        this.leaderCode = source["leaderCode"];
	        this.leaderName = source["leaderName"];
	        this.leaderChangePct = source["leaderChangePct"];
	        this.sampleCodes = source["sampleCodes"];
	    }
	}
	
	export class SourceIndicatorRow {
	    overview?: QuoteWindowSummary;
	    ma5?: number;
	    ma10?: number;
	    ma20?: number;
	    isYellow: boolean;
	    yellowOut: boolean;
	    isOrange: boolean;
	    bottomRec: boolean;
	    orangeToRec: boolean;
	    bottomConfirm: boolean;
	    weakRec: boolean;
	    tdText: string;
	    boxUpper?: number;
	    boxLower?: number;
	    boxWidthPct?: number;
	    volRatio5?: number;
	    frozenUpper?: number;
	    isFlat: boolean;
	    isTight: boolean;
	    isBreakout: boolean;
	    isResonance: boolean;
	    boxText: string;
	    volCode: string;
	    isV5Dn: boolean;
	    isV2Dn: boolean;
	    isVolYin: boolean;
	    isVolYinY: boolean;
	    heapWma5?: number;
	    heapWma5Up: boolean;
	    isHeapWma5: boolean;
	    heapMa5?: number;
	    heapStatus: string;
	    isLiangWang: boolean;
	    liangWangStatus?: string;
	    isAmoNewHigh: boolean;
	    volText: string;
	    predictedVolume?: number;
	    xys0?: number;
	    xys1?: number;
	    xys2?: number;
	    fishGold: boolean;
	    cys13?: number;
	    cysEstimated: boolean;
	    cysStatus: string;
	    xyshsl?: number;
	    fishLevel: number;
	    fishTierStatus: string;
	    fishText: string;
	    marks: string[];
	
	    static createFrom(source: any = {}) {
	        return new SourceIndicatorRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.overview = this.convertValues(source["overview"], QuoteWindowSummary);
	        this.ma5 = source["ma5"];
	        this.ma10 = source["ma10"];
	        this.ma20 = source["ma20"];
	        this.isYellow = source["isYellow"];
	        this.yellowOut = source["yellowOut"];
	        this.isOrange = source["isOrange"];
	        this.bottomRec = source["bottomRec"];
	        this.orangeToRec = source["orangeToRec"];
	        this.bottomConfirm = source["bottomConfirm"];
	        this.weakRec = source["weakRec"];
	        this.tdText = source["tdText"];
	        this.boxUpper = source["boxUpper"];
	        this.boxLower = source["boxLower"];
	        this.boxWidthPct = source["boxWidthPct"];
	        this.volRatio5 = source["volRatio5"];
	        this.frozenUpper = source["frozenUpper"];
	        this.isFlat = source["isFlat"];
	        this.isTight = source["isTight"];
	        this.isBreakout = source["isBreakout"];
	        this.isResonance = source["isResonance"];
	        this.boxText = source["boxText"];
	        this.volCode = source["volCode"];
	        this.isV5Dn = source["isV5Dn"];
	        this.isV2Dn = source["isV2Dn"];
	        this.isVolYin = source["isVolYin"];
	        this.isVolYinY = source["isVolYinY"];
	        this.heapWma5 = source["heapWma5"];
	        this.heapWma5Up = source["heapWma5Up"];
	        this.isHeapWma5 = source["isHeapWma5"];
	        this.heapMa5 = source["heapMa5"];
	        this.heapStatus = source["heapStatus"];
	        this.isLiangWang = source["isLiangWang"];
	        this.liangWangStatus = source["liangWangStatus"];
	        this.isAmoNewHigh = source["isAmoNewHigh"];
	        this.volText = source["volText"];
	        this.predictedVolume = source["predictedVolume"];
	        this.xys0 = source["xys0"];
	        this.xys1 = source["xys1"];
	        this.xys2 = source["xys2"];
	        this.fishGold = source["fishGold"];
	        this.cys13 = source["cys13"];
	        this.cysEstimated = source["cysEstimated"];
	        this.cysStatus = source["cysStatus"];
	        this.xyshsl = source["xyshsl"];
	        this.fishLevel = source["fishLevel"];
	        this.fishTierStatus = source["fishTierStatus"];
	        this.fishText = source["fishText"];
	        this.marks = source["marks"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StudyHorizonStat {
	    horizon: number;
	    samples: number;
	    winCount: number;
	    winRatePct: number;
	    meanPct: number;
	    medianPct: number;
	    p10Pct: number;
	    p90Pct: number;
	    marketMeanPct: number;
	    excessMeanPct: number;
	
	    static createFrom(source: any = {}) {
	        return new StudyHorizonStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.horizon = source["horizon"];
	        this.samples = source["samples"];
	        this.winCount = source["winCount"];
	        this.winRatePct = source["winRatePct"];
	        this.meanPct = source["meanPct"];
	        this.medianPct = source["medianPct"];
	        this.p10Pct = source["p10Pct"];
	        this.p90Pct = source["p90Pct"];
	        this.marketMeanPct = source["marketMeanPct"];
	        this.excessMeanPct = source["excessMeanPct"];
	    }
	}
	export class StudyGroupStat {
	    key: string;
	    rawSignals: number;
	    dedupSignals: number;
	    tradableHits: number;
	    pendingCount: number;
	    horizons?: StudyHorizonStat[];
	
	    static createFrom(source: any = {}) {
	        return new StudyGroupStat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.rawSignals = source["rawSignals"];
	        this.dedupSignals = source["dedupSignals"];
	        this.tradableHits = source["tradableHits"];
	        this.pendingCount = source["pendingCount"];
	        this.horizons = this.convertValues(source["horizons"], StudyHorizonStat);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StudyHit {
	    code: string;
	    name: string;
	    signalDate: string;
	    triggerDate: string;
	    entryDate?: string;
	    signalClose: number;
	    entryOpen?: number;
	    tradable: boolean;
	    entryPending?: boolean;
	    entryNote?: string;
	    untradableReason?: string;
	    returns?: Record<number, number>;
	    evidence?: HitEvidence[];
	    keyBars?: KeyBarRef[];
	
	    static createFrom(source: any = {}) {
	        return new StudyHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.signalDate = source["signalDate"];
	        this.triggerDate = source["triggerDate"];
	        this.entryDate = source["entryDate"];
	        this.signalClose = source["signalClose"];
	        this.entryOpen = source["entryOpen"];
	        this.tradable = source["tradable"];
	        this.entryPending = source["entryPending"];
	        this.entryNote = source["entryNote"];
	        this.untradableReason = source["untradableReason"];
	        this.returns = source["returns"];
	        this.evidence = this.convertValues(source["evidence"], HitEvidence);
	        this.keyBars = this.convertValues(source["keyBars"], KeyBarRef);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class StudyResult {
	    expressions: string[];
	    startDate: string;
	    endDate: string;
	    tradingDays: number;
	    requiredBars: number;
	    warmupWarning?: string;
	    universeCount: number;
	    cooldownDays: number;
	    rawSignals: number;
	    dedupSignals: number;
	    evaluatedPairs?: number;
	    unknownPairs?: number;
	    tradableSignals: number;
	    pendingCount: number;
	    untradableCount: number;
	    pointInTimeQfq: boolean;
	    entryBenchmark: string;
	    horizons: StudyHorizonStat[];
	    byYear?: StudyGroupStat[];
	    bySignalDate?: StudyGroupStat[];
	    hits: StudyHit[];
	    hitsTruncated?: boolean;
	    calendarFallback?: boolean;
	    missingDates?: string[];
	
	    static createFrom(source: any = {}) {
	        return new StudyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.expressions = source["expressions"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.tradingDays = source["tradingDays"];
	        this.requiredBars = source["requiredBars"];
	        this.warmupWarning = source["warmupWarning"];
	        this.universeCount = source["universeCount"];
	        this.cooldownDays = source["cooldownDays"];
	        this.rawSignals = source["rawSignals"];
	        this.dedupSignals = source["dedupSignals"];
	        this.evaluatedPairs = source["evaluatedPairs"];
	        this.unknownPairs = source["unknownPairs"];
	        this.tradableSignals = source["tradableSignals"];
	        this.pendingCount = source["pendingCount"];
	        this.untradableCount = source["untradableCount"];
	        this.pointInTimeQfq = source["pointInTimeQfq"];
	        this.entryBenchmark = source["entryBenchmark"];
	        this.horizons = this.convertValues(source["horizons"], StudyHorizonStat);
	        this.byYear = this.convertValues(source["byYear"], StudyGroupStat);
	        this.bySignalDate = this.convertValues(source["bySignalDate"], StudyGroupStat);
	        this.hits = this.convertValues(source["hits"], StudyHit);
	        this.hitsTruncated = source["hitsTruncated"];
	        this.calendarFallback = source["calendarFallback"];
	        this.missingDates = source["missingDates"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace securitycatalog {
	
	export class FundBasic {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    code: string;
	    name: string;
	    fullName: string;
	    type: string;
	    establishment: string;
	    scale: string;
	    company: string;
	    manager: string;
	    rating: string;
	    trackingTarget: string;
	    netUnitValue?: number;
	    netUnitValueDate: string;
	    netEstimatedUnit?: number;
	    netEstimatedUnitTime: string;
	    netAccumulated?: number;
	    netGrowth1?: number;
	    netGrowth3?: number;
	    netGrowth6?: number;
	    netGrowth12?: number;
	    netGrowth36?: number;
	    netGrowth60?: number;
	    netGrowthYTD?: number;
	    netGrowthAll?: number;
	
	    static createFrom(source: any = {}) {
	        return new FundBasic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.code = source["code"];
	        this.name = source["name"];
	        this.fullName = source["fullName"];
	        this.type = source["type"];
	        this.establishment = source["establishment"];
	        this.scale = source["scale"];
	        this.company = source["company"];
	        this.manager = source["manager"];
	        this.rating = source["rating"];
	        this.trackingTarget = source["trackingTarget"];
	        this.netUnitValue = source["netUnitValue"];
	        this.netUnitValueDate = source["netUnitValueDate"];
	        this.netEstimatedUnit = source["netEstimatedUnit"];
	        this.netEstimatedUnitTime = source["netEstimatedUnitTime"];
	        this.netAccumulated = source["netAccumulated"];
	        this.netGrowth1 = source["netGrowth1"];
	        this.netGrowth3 = source["netGrowth3"];
	        this.netGrowth6 = source["netGrowth6"];
	        this.netGrowth12 = source["netGrowth12"];
	        this.netGrowth36 = source["netGrowth36"];
	        this.netGrowth60 = source["netGrowth60"];
	        this.netGrowthYTD = source["netGrowthYTD"];
	        this.netGrowthAll = source["netGrowthAll"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StockBasic {
	    ID: number;
	    // Go type: time
	    CreatedAt: any;
	    // Go type: time
	    UpdatedAt: any;
	    // Go type: gorm
	    DeletedAt: any;
	    ts_code: string;
	    symbol: string;
	    name: string;
	    area: string;
	    industry: string;
	    fullname: string;
	    enname: string;
	    cnspell: string;
	    market: string;
	    exchange: string;
	    curr_type: string;
	    list_status: string;
	    list_date: string;
	    delist_date: string;
	    is_hs: string;
	    act_name: string;
	    act_ent_type: string;
	    bk_name: string;
	    bk_code: string;
	
	    static createFrom(source: any = {}) {
	        return new StockBasic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.CreatedAt = this.convertValues(source["CreatedAt"], null);
	        this.UpdatedAt = this.convertValues(source["UpdatedAt"], null);
	        this.DeletedAt = this.convertValues(source["DeletedAt"], null);
	        this.ts_code = source["ts_code"];
	        this.symbol = source["symbol"];
	        this.name = source["name"];
	        this.area = source["area"];
	        this.industry = source["industry"];
	        this.fullname = source["fullname"];
	        this.enname = source["enname"];
	        this.cnspell = source["cnspell"];
	        this.market = source["market"];
	        this.exchange = source["exchange"];
	        this.curr_type = source["curr_type"];
	        this.list_status = source["list_status"];
	        this.list_date = source["list_date"];
	        this.delist_date = source["delist_date"];
	        this.is_hs = source["is_hs"];
	        this.act_name = source["act_name"];
	        this.act_ent_type = source["act_ent_type"];
	        this.bk_name = source["bk_name"];
	        this.bk_code = source["bk_code"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace workflow {
	
	export class Node {
	    id: string;
	    kind: string;
	    title?: string;
	    depends_on?: string[];
	    config?: number[];
	    data?: string;
	    script_id?: string;
	    prompt?: string;
	    output?: string;
	    temporary?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Node(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.depends_on = source["depends_on"];
	        this.config = source["config"];
	        this.data = source["data"];
	        this.script_id = source["script_id"];
	        this.prompt = source["prompt"];
	        this.output = source["output"];
	        this.temporary = source["temporary"];
	    }
	}
	export class NodeInput {
	    day: string;
	    trigger?: number[];
	    config?: number[];
	    upstream: Record<string, Array<number>>;
	
	    static createFrom(source: any = {}) {
	        return new NodeInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.day = source["day"];
	        this.trigger = source["trigger"];
	        this.config = source["config"];
	        this.upstream = source["upstream"];
	    }
	}
	export class ScriptCandidate {
	    language: string;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new ScriptCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.language = source["language"];
	        this.body = source["body"];
	    }
	}
	export class NodeRun {
	    definition: Node;
	    status: string;
	    input: NodeInput;
	    output?: number[];
	    candidate?: ScriptCandidate;
	    // Go type: time
	    started_at: any;
	    elapsed_ms: number;
	    reused?: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new NodeRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.definition = this.convertValues(source["definition"], Node);
	        this.status = source["status"];
	        this.input = this.convertValues(source["input"], NodeInput);
	        this.output = source["output"];
	        this.candidate = this.convertValues(source["candidate"], ScriptCandidate);
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.elapsed_ms = source["elapsed_ms"];
	        this.reused = source["reused"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Run {
	    id: string;
	    workflow_id: string;
	    day: string;
	    parent_run_id?: string;
	    branch_node_id?: string;
	    status: string;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    finished_at?: any;
	    input?: number[];
	    nodes: Record<string, NodeRun>;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Run(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.workflow_id = source["workflow_id"];
	        this.day = source["day"];
	        this.parent_run_id = source["parent_run_id"];
	        this.branch_node_id = source["branch_node_id"];
	        this.status = source["status"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.finished_at = this.convertValues(source["finished_at"], null);
	        this.input = source["input"];
	        this.nodes = this.convertValues(source["nodes"], NodeRun, true);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunBranchRequest {
	    workflow_id: string;
	    source_run_id: string;
	    node_id: string;
	
	    static createFrom(source: any = {}) {
	        return new RunBranchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workflow_id = source["workflow_id"];
	        this.source_run_id = source["source_run_id"];
	        this.node_id = source["node_id"];
	    }
	}
	export class RunRequest {
	    workflow_id: string;
	    day?: string;
	    input?: number[];
	
	    static createFrom(source: any = {}) {
	        return new RunRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workflow_id = source["workflow_id"];
	        this.day = source["day"];
	        this.input = source["input"];
	    }
	}
	
	export class SolidifyRequest {
	    workflow_id: string;
	    node_id: string;
	    source_run_id: string;
	    script?: ScriptCandidate;
	
	    static createFrom(source: any = {}) {
	        return new SolidifyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workflow_id = source["workflow_id"];
	        this.node_id = source["node_id"];
	        this.source_run_id = source["source_run_id"];
	        this.script = this.convertValues(source["script"], ScriptCandidate);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Workflow {
	    id: string;
	    title: string;
	    nodes: Node[];
	
	    static createFrom(source: any = {}) {
	        return new Workflow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.nodes = this.convertValues(source["nodes"], Node);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SolidifyResult {
	    workflow: Workflow;
	    script_id: string;
	    output: number[];
	
	    static createFrom(source: any = {}) {
	        return new SolidifyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workflow = this.convertValues(source["workflow"], Workflow);
	        this.script_id = source["script_id"];
	        this.output = source["output"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelineEvent {
	    id: string;
	    day: string;
	    // Go type: time
	    at: any;
	    kind: string;
	    run_id?: string;
	    node_id?: string;
	    text: string;
	    entities?: string[];
	    snapshot?: number[];
	
	    static createFrom(source: any = {}) {
	        return new TimelineEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.day = source["day"];
	        this.at = this.convertValues(source["at"], null);
	        this.kind = source["kind"];
	        this.run_id = source["run_id"];
	        this.node_id = source["node_id"];
	        this.text = source["text"];
	        this.entities = source["entities"];
	        this.snapshot = source["snapshot"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelineNote {
	    text: string;
	    entities?: string[];
	    snapshot?: number[];
	
	    static createFrom(source: any = {}) {
	        return new TimelineNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.entities = source["entities"];
	        this.snapshot = source["snapshot"];
	    }
	}

}

