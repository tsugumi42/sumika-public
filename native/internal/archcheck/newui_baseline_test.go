package archcheck

// uiKitBaseline 是“页面直接 import 组件库”的存量：规则见 newui_test.go 开头。
// 旧界面外壳、MewTypeUI 与 CrychicUI 已整体退役，基线收紧为 0，不允许再引入任何直接依赖。
var uiKitBaseline = map[string][]string{}

// uiKitBaselineMax 锁定为 0：全仓禁止再直接 import MewTypeUI / CrychicUI 等旧组件库。
const uiKitBaselineMax = 0

var uiKitBaselineReason = map[string]string{}
