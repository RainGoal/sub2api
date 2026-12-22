package service

import "net/http"

func (s *OpenAIGatewayService) SetPluginManager(manager *PluginManager) {
	s.pluginManager = manager
}

// doOpenAIUpstream 只在 OpenAI OAuth 能力绑定已启用时把真实请求交给插件。
// 插件返回标准 http.Response，响应解析、错误映射、SSE 和计费仍由现有核心链处理。
func (s *OpenAIGatewayService) doOpenAIUpstream(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	// Pin the routing decision across the replay check and send. In
	// particular, a direct replay cannot be diverted into a new plugin.
	plugin := s.pluginManager.openAIOAuthRoute(account)
	return timeoutHTTPRoute(request, s.timeoutService, account.ID, plugin != nil, func(wire *http.Request) (*http.Response, error) {
		return s.sendOpenAIUpstream(wire, proxyURL, account, plugin)
	})
}

func (s *OpenAIGatewayService) sendOpenAIUpstream(request *http.Request, proxyURL string, account *Account, plugin *pluginRoute) (*http.Response, error) {
	if plugin != nil {
		response, _, err := s.pluginManager.roundTripOpenAIOAuth(request.Context(), request, proxyURL, account, plugin)
		return response, err
	}
	// Compress only what goes over the wire, after every step that reads or
	// rewrites the body (including plugins) has run.
	if err := applyCodexRequestCompression(request, account); err != nil {
		return nil, err
	}
	if a := currentTimeoutAttempt(request.Context()); a != nil && a.replay.Active() {
		s.RecordOpenAIAccountSwitch()
	}
	return s.httpUpstream.Do(request, proxyURL, account.ID, account.Concurrency)
}

// doOpenAIAccountTestUpstream 让 OpenAI OAuth 账号测试与真实转发使用同一插件路径。
// API Key 和未命中插件的账号保持各自原有的 HTTPUpstream 行为。
func (s *AccountTestService) doOpenAIAccountTestUpstream(
	request *http.Request,
	proxyURL string,
	account *Account,
	useTLSFallback bool,
) (*http.Response, error) {
	if s.pluginManager != nil {
		response, handled, err := s.pluginManager.RoundTripOpenAIOAuth(request.Context(), request, proxyURL, account)
		if handled {
			return response, err
		}
	}
	if useTLSFallback {
		return s.httpUpstream.DoWithTLS(
			request,
			proxyURL,
			account.ID,
			account.Concurrency,
			s.tlsFPProfileService.ResolveTLSProfile(account),
		)
	}
	return s.httpUpstream.Do(request, proxyURL, account.ID, account.Concurrency)
}
