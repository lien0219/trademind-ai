package configstatus

import (
	"context"
	"strings"
)

// Douyin adapter capability items.
// These items report code-implementation status, NOT E2E verified status.
// Real credential verification is deliberately deferred.

const (
	douyinSettingsURL = "/settings/platforms?platform=douyin_shop"
	douyinImpactScope = "抖店连接与店铺授权"
	StatusCodeReady   = "代码已实现"
)

func (s *Service) douyinOAuthItem(ctx context.Context) Item {
	it := Item{
		Key:         "p3_douyin_oauth",
		Title:       "抖店授权",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		NextAction:  "核对应用 Key、应用密钥和服务编号，完成店铺授权",
	}
	plain, err := s.readDouyinSettings(ctx)
	if err != nil {
		it.Status = StatusConfigError
		it.Summary = "读取抖店配置失败"
		return it
	}
	if strings.TrimSpace(plain["service_id"]) == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = "未配置服务编号，无法生成授权地址。"
		return it
	}
	if strings.TrimSpace(plain["redirect_uri"]) == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = "未配置授权回调地址。"
		return it
	}
	it.Status = StatusCodeReady
	it.Summary = "已填写服务编号和授权回调地址。"
	return it
}

func (s *Service) douyinTokenItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_token",
		Title:       "抖店访问令牌刷新",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "同时收到多个刷新请求时只刷新一次。",
	}
}

func (s *Service) douyinCatalogItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_catalog",
		Title:       "抖店类目同步",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "支持同步商品类目和类目属性。",
	}
}

func (s *Service) douyinImageItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_image",
		Title:       "抖店图片上传",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "内容相同的图片可复用上传结果。",
	}
}

func (s *Service) douyinDraftItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_draft",
		Title:       "抖店商品草稿创建",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "创建平台草稿不会自动上架商品。请到平台后台确认并提交。",
	}
}

func (s *Service) douyinOrderItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_order",
		Title:       "抖店订单同步",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "支持同步订单列表和订单详情。",
	}
}

func (s *Service) douyinInventoryItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_inventory",
		Title:       "抖店库存查询与同步",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
		Status:      StatusCodeReady,
		Summary:     "支持查询和同步商品规格库存。",
	}
}

func (s *Service) douyinCustomerItem(_ context.Context) Item {
	return Item{
		Key:         "p3_douyin_customer",
		Title:       "抖店客服消息",
		SettingsURL: douyinSettingsURL,
		ImpactScope: "客服消息收发",
		Status:      StatusAwaitingCredential,
		Summary:     "客服消息接口暂未开放，需先确认平台接口要求。",
		NextAction:  "向抖店开放平台申请客服消息权限",
	}
}

func (s *Service) douyinWebhookItem(ctx context.Context) Item {
	it := Item{
		Key:         "p3_douyin_webhook",
		Title:       "抖店回调签名验证",
		SettingsURL: douyinSettingsURL,
		ImpactScope: douyinImpactScope,
	}
	plain, err := s.readDouyinSettings(ctx)
	if err != nil {
		it.Status = StatusConfigError
		it.Summary = "读取抖店配置失败"
		return it
	}
	if strings.TrimSpace(plain["app_secret"]) == "" {
		it.Status = StatusAwaitingCredential
		it.Summary = "未配置应用密钥，无法验证回调签名。"
		return it
	}
	it.Status = StatusCodeReady
	it.Summary = "已配置用于验证回调签名的应用密钥。"
	return it
}

func (s *Service) readDouyinSettings(ctx context.Context) (map[string]string, error) {
	if s == nil || s.Settings == nil {
		return nil, nil
	}
	return s.group(ctx, "platform_douyin_shop")
}
