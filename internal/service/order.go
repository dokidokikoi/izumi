package service

import "strings"

// isRandomOrder 判断前端传入的排序值是否表示随机排序。
// 兼容 random / rand 以及带括号的函数写法。
func isRandomOrder(order string) bool {
	switch strings.ToLower(strings.TrimSpace(order)) {
	case "random", "rand", "random()", "rand()":
		return true
	default:
		return false
	}
}
