package gui

import (
	"github.com/yetone/magpie/internal/provider"
)

// translateAuto 是设置里「自动」对应的模型：图像识别选中的那个，没有就空。
// 记忆和资料库市场已经去掉，不再读它们的选择。
func translateAuto() (string, error) {
	if v := provider.HeldSettings().Vision; v != "" && v != "off" && pickFound(v) {
		return v, nil
	}
	return "", nil
}

// translateMissing 是用户选过、但现在已经找不到的模型；找不到才返回原值。
func translateMissing(v string) string {
	if v != "" && v != "off" && !pickFound(v) {
		return v
	}
	return ""
}

// pickFound 表示这个名字还能解析到一个供应商的模型或路由组。
func pickFound(m string) bool {
	_, _, ok := provider.Resolve(m)
	return ok
}
