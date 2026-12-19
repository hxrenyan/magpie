package gateway

// SendStart 是按 magpie 的网关方式启动一个代理时要用的环境和参数，
// 由 internal/agent 在启动时填上。产物评论已经去掉，这里只留这个入口，
// 旧配置和测试仍能读到怎么启动。
var SendStart func(agent string) (env, args []string)
