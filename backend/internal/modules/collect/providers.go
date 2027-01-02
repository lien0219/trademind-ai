package collect

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/trademind-ai/trademind/backend/internal/modules/tenantconfig"
	"github.com/trademind-ai/trademind/backend/internal/pkg/httppublic"
)

// CollectProviderDTO is one row from Collector GET /v1/providers (and admin GET /api/v1/collect/providers).
type CollectProviderDTO struct {
	Source         string   `json:"source"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Status         string   `json:"status"`
	BatchSupported bool     `json:"batchSupported"`
	BatchMaxItems  int      `json:"batchMaxItems,omitempty"`
	URLPatterns    []string `json:"urlPatterns"`
	Features       []string `json:"features"`
	Notes          string   `json:"notes"`
	CatalogOrigin  string   `json:"catalogOrigin,omitempty"`
}

var (
	ErrUnknownCollectSource      = errors.New("unknown collect source")
	ErrProviderNotAvailable      = errors.New("Provider not available")
	ErrBatchCollectNotSupported  = errors.New("batch collect is not supported for this provider")
	ErrCollectURLNeedsHTTPScheme = errors.New("url must start with http:// or https://")
	ErrCollectURLsNeedHTTPScheme = errors.New("each url must start with http:// or https://")
)

func defaultCollectProvidersFallback() []CollectProviderDTO {
	return []CollectProviderDTO{
		{
			Source:         "1688",
			Name:           "1688采集器",
			Description:    "采集 1688 商品详情页，支持标题、主图、详情图、属性、SKU",
			Status:         "available",
			BatchSupported: true,
			URLPatterns:    []string{"https://detail.1688.com/offer/*.html"},
			Features:       []string{"title", "mainImages", "descriptionImages", "attributes", "skus"},
			Notes:          "",
		},
		{
			Source:         "pinduoduo",
			Name:           "拼多多采集器",
			Description:    "采集拼多多批发商品详情，支持标题、价格、主图、规格等基础字段。",
			Status:         "available",
			BatchSupported: true,
			URLPatterns: []string{
				"https://pifa.pinduoduo.com/goods/detail/?gid=*",
				"https://pifa.pinduoduo.com/goods/detail/?goods_id=*",
			},
			Features: []string{"title", "price", "mainImages", "descriptionImages", "attributes", "skus"},
			Notes:    "批量采集默认限速，建议先少量测试。",
		},
		{
			Source:         "taobao_tmall",
			Name:           "淘宝/天猫采集器",
			Description:    "采集淘宝、天猫商品详情，支持标题、价格、主图、详情图、商品参数和商品规格。部分商品可能需要登录或人工确认。",
			Status:         "available",
			BatchSupported: true,
			URLPatterns: []string{
				"https://item.taobao.com/item.htm?id=*",
				"https://detail.tmall.com/item.htm?id=*",
				"https://detail.tmall.hk/item.htm?id=*",
				"https://world.taobao.com/item/*.htm",
				"https://world.taobao.com/item/*.html",
				"https://chaoshi.tmall.com/item.htm?id=*",
				"https://ju.taobao.com/item.htm?id=*",
			},
			Features: []string{"title", "price", "mainImages", "descriptionImages", "attributes", "skus"},
			Notes:    "淘宝/天猫批量采集已开放。为保证稳定性，系统会逐条采集商品，建议每批不超过 20 条。",
		},
		{
			Source:         "aliexpress",
			Name:           "速卖通采集器",
			Description:    "采集 AliExpress 商品详情页，提取标题、图片、属性、SKU 等信息",
			Status:         "beta",
			BatchSupported: false,
			URLPatterns: []string{
				"https://aliexpress.com/item/*.html",
				"https://aliexpress.com/item/*.htm",
				"https://*.aliexpress.com/item/*.html",
				"https://*.aliexpress.com/item/*.htm",
			},
			Features: []string{"title", "mainImages", "descriptionImages", "attributes", "skus"},
			Notes:    "部分页面受风控影响，SKU/详情图抽取可能不完整；批量采集暂不开放。",
		},
		{
			Source:         "shein_temu",
			Name:           "SHEIN/Temu采集器",
			Description:    "公开结构化数据解析候选，待分别完成平台预生产验收。",
			Status:         "planned",
			BatchSupported: false,
			URLPatterns:    []string{},
			Features:       []string{},
			Notes:          "当前不接受采集任务，需逐平台完成隔离预生产验收后再启用。",
		},
		{
			Source:         "custom",
			Name:           "自定义链接采集器",
			Description:    "适合采集没有专用采集器的网站商品页，可采集商品标题、价格、图片、参数等基础信息。",
			Status:         "beta",
			BatchSupported: false,
			URLPatterns:    []string{"https://example.com/product/..."},
			Features:       []string{"title", "price", "mainImages", "descriptionImages", "attributes"},
			Notes:          "商品规格、库存、动态价格不保证完整。使用前建议先测试采集规则。已支持的平台请优先使用专用采集器；自定义链接批量采集暂未开放。",
		},
	}
}

func canonicalCollectProviderSource(source string) string {
	key := strings.ToLower(strings.TrimSpace(source))
	switch key {
	case "pdd":
		return "pinduoduo"
	case "taobao":
		return "taobao_tmall"
	default:
		return key
	}
}

func checkCollectSourcePolicy(cfg tenantconfig.Collect, source string) error {
	if err := tenantconfig.CheckCollectSource(cfg, source); err == nil {
		return nil
	} else if canonical := canonicalCollectProviderSource(source); canonical != source {
		if canonicalErr := tenantconfig.CheckCollectSource(cfg, canonical); canonicalErr == nil {
			return nil
		}
		return err
	} else {
		return err
	}
}

func findCollectProvider(list []CollectProviderDTO, source string) *CollectProviderDTO {
	key := canonicalCollectProviderSource(source)
	if key == "" {
		return nil
	}
	for i := range list {
		if strings.ToLower(strings.TrimSpace(list[i].Source)) == key {
			return &list[i]
		}
	}
	return nil
}

// liveCollectProviders is the admission check; an offline catalogue cannot admit tasks.
func (s *Service) liveCollectProviders(ctx context.Context) ([]CollectProviderDTO, error) {
	if s == nil || s.Client == nil {
		return nil, ErrCollectCatalogUnavailable
	}
	list, err := s.Client.FetchProviders(ctx)
	if err != nil || len(list) == 0 {
		return nil, ErrCollectCatalogUnavailable
	}
	return list, nil
}

// ResolveCollectProviders preserves the static metadata for internal platform recognition.
// Callers must not use it to authorize task submission.
func (s *Service) ResolveCollectProviders(ctx context.Context) []CollectProviderDTO {
	list, err := s.liveCollectProviders(ctx)
	if err != nil {
		return defaultCollectProvidersFallback()
	}
	return list
}

func (s *Service) collectProviderCatalog(ctx context.Context, tenantID int64) []CollectProviderDTO {
	list, err := s.liveCollectProviders(ctx)
	if err != nil {
		list = defaultCollectProvidersFallback()
		for i := range list {
			list[i].CatalogOrigin = "fallback"
			list[i].Status = "disabled"
			list[i].BatchSupported = false
			list[i].Notes = ""
		}
	} else {
		for i := range list {
			list[i].CatalogOrigin = "live"
			list[i].BatchMaxItems = 0 // never trust limits from the upstream catalogue
		}
		s.addBatchLimits(ctx, tenantID, list)
	}
	return list
}

// Show the same caps as batch admission. A failed policy read must not
// prevent single-link use of the catalogue. Creation rechecks all policies.
func (s *Service) addBatchLimits(ctx context.Context, tenantID int64, list []CollectProviderDTO) {
	var tenantCap int
	if tenantID > 0 && s.DB != nil {
		policy, _, err := tenantconfig.ReadCollect(ctx, s.DB, tenantID)
		if err != nil {
			return
		}
		tenantCap = policy.MaxBatchURLs
	}
	limits, err := s.Settings.BatchLimits(ctx)
	if err != nil {
		return
	}
	for i := range list {
		if list[i].BatchSupported {
			list[i].BatchMaxItems = s.batchMaxURLsForSource(ctx, list[i].Source, tenantCap, limits["collect_batch_max_urls"])
		}
	}
}

// ValidateSourceForCollect requires the live registry. Single-link tasks can use
// available or beta sources; batches require available and batchSupported.
func (s *Service) ValidateSourceForCollect(ctx context.Context, source string, requireBatch bool) error {
	provs, err := s.liveCollectProviders(ctx)
	if err != nil {
		return err
	}
	p := findCollectProvider(provs, source)
	if p == nil {
		return ErrUnknownCollectSource
	}
	status := strings.TrimSpace(strings.ToLower(p.Status))
	if requireBatch {
		if status != "available" {
			return ErrProviderNotAvailable
		}
		if !p.BatchSupported {
			return ErrBatchCollectNotSupported
		}
		return nil
	}
	if status != "available" && status != "beta" {
		return ErrProviderNotAvailable
	}
	return nil
}

func looksLikeCollectURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.User != nil || u.Hostname() == "" {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	return (scheme == "http" || scheme == "https") && httppublic.IsPublicHTTPURL(raw)
}
