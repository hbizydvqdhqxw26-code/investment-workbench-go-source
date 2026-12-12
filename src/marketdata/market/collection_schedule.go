package market

// BoardFundCollectionSchedule is shared by both board fund snapshot collectors.
// Five-minute observations retain the daily closing rollup with bounded storage.
const BoardFundCollectionSchedule = "@every 300s"
