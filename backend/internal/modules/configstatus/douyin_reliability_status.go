package configstatus

import (
	"context"

	platformdouyin "github.com/trademind-ai/trademind/backend/internal/providers/platform/douyinshop"
)

func (s *Service) douyinReliabilitySummaryItem(_ context.Context) Item {
	return Item{
		Key:         "p31_closure_summary",
		Title:       "抖店接入范围",
		SettingsURL: "/settings/config-status",
		ImpactScope: "抖店订单与平台接口权限",
		Status:      StatusCodeReady,
		Summary:     "支持接收订单通知。受限接口需先取得平台授权。",
		NextAction:  "使用已授权店铺运行连接检查",
	}
}

func (s *Service) douyinOrderWebhookItem(_ context.Context) Item {
	return Item{
		Key:         "p31_douyin_order_webhook",
		Title:       "订单通知处理",
		SettingsURL: "/settings/config-status",
		Status:      StatusCodeReady,
		Summary:     "订单同步和通知共用更新规则，防止重复写入或旧消息覆盖新状态。",
	}
}

func (s *Service) aiApplyReconciliationItem(_ context.Context) Item {
	return Item{
		Key:         "p31_ai_apply_reconcile",
		Title:       "AI 结果恢复",
		SettingsURL: "/settings/config-status",
		Status:      StatusCodeReady,
		Summary:     "应用文案或图片时如遇中断，可核对并恢复处理结果。",
	}
}

func (s *Service) douyinDraftReconciliationItem(_ context.Context) Item {
	return Item{
		Key:         "p31_douyin_draft_reconcile",
		Title:       "平台草稿核对",
		SettingsURL: "/settings/config-status",
		Status:      StatusCodeReady,
		Summary:     "创建前核对平台草稿，避免在结果未知时重复创建。",
	}
}

func (s *Service) douyinTokenRecoveryItem(_ context.Context) Item {
	return Item{
		Key:         "p31_douyin_token_recovery",
		Title:       "访问令牌刷新保护",
		SettingsURL: "/settings/platforms?platform=douyin_shop",
		Status:      StatusCodeReady,
		Summary:     "刷新时会核对访问令牌版本，防止旧令牌覆盖新令牌。",
	}
}

func (s *Service) douyinBrandItem(_ context.Context) Item {
	return Item{
		Key:         "p31_douyin_brand",
		Title:       "抖店品牌查询",
		SettingsURL: "/settings/platforms?platform=douyin_shop",
		ImpactScope: "商品品牌选择",
		Status:      StatusAwaitingCredential,
		Summary:     "品牌查询暂未开放，可手动填写品牌编号。",
	}
}

func (s *Service) douyinWebhookContractItem(ctx context.Context) Item {
	it := Item{
		Key:         "p31_douyin_webhook_signature",
		Title:       "Webhook 签名契约版本",
		SettingsURL: "/settings/platforms?platform=douyin_shop",
	}
	appEnv := ""
	if s != nil && s.Config != nil {
		appEnv = s.Config.AppEnv
	}
	st := platformdouyin.NewDefaultContractGate(appEnv).Status(platformdouyin.CapDouyinWebhookSignatureV1)
	it.Summary = "douyin_webhook_signature_v1 · " + st.Status + " · " + st.Message
	if st.Status == platformdouyin.ContractStatusFixtureVerified {
		it.Status = StatusAwaitingCredential
	} else {
		it.Status = StatusCodeReady
	}
	return it
}
