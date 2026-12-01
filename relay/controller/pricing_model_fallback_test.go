package controller

import (
	"testing"

	"github.com/songquanpeng/one-api/common"
	relaymodel "github.com/songquanpeng/one-api/relay/model"
	"github.com/songquanpeng/one-api/relay/util"
)

const (
	fallbackOriginModel = "fallback-origin-model"
	fallbackActualModel = "global.anthropic.fallback-actual-model"
	fallbackOtherModel  = "fallback-other-model"
	fallbackPricedModel = "fallback-priced-model"
)

func TestResolvePricingModelName(t *testing.T) {
	setupOpenAIPriceMaps(t)
	common.ModelRatio[fallbackOriginModel] = 2.5
	common.ModelRatio[fallbackOtherModel] = 4
	common.ModelPrice[fallbackPricedModel] = 0.1
	for _, tc := range []struct {
		name, origin, actual, want string
	}{
		{"no_mapping", fallbackOriginModel, fallbackOriginModel, fallbackOriginModel},
		{"no_origin", "", fallbackActualModel, fallbackActualModel},
		{"actual_has_ratio", fallbackOriginModel, fallbackOtherModel, fallbackOtherModel},
		{"actual_has_fixed_price", fallbackOriginModel, fallbackPricedModel, fallbackPricedModel},
		{"actual_missing_fallback_origin", fallbackOriginModel, fallbackActualModel, fallbackOriginModel},
		{"both_missing_keep_actual", "fallback-unknown-origin", fallbackActualModel, fallbackActualModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta := &util.RelayMeta{OriginModelName: tc.origin, ActualModelName: tc.actual}
			if got := resolvePricingModelName(pricingTestContext(), meta); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestChatPostConsumeFallsBackToOriginPricing(t *testing.T) {
	setupOpenAIPriceMaps(t)
	db := setupServiceTierLogDB(t)
	common.ModelRatio[fallbackOriginModel], common.CompletionRatio[fallbackOriginModel] = 2.5, 5
	c := pricingTestContext()
	meta := pricingTestMeta(fallbackOriginModel)
	meta.ActualModelName = fallbackActualModel
	meta.PricingModelName = resolvePricingModelName(c, meta)
	modelRatio := common.GetModelRatio(meta.PricingModel())
	if modelRatio != 2.5 {
		t.Fatalf("model ratio=%v, want 2.5", modelRatio)
	}
	postConsumeQuota(c.Request.Context(), c, pricingTestUsage(1000, 100, 0, 0), meta, &relaymodel.GeneralOpenAIRequest{Model: fallbackActualModel}, modelRatio, 0, modelRatio, 1, 1, "", "", 0)
	// 1000×2.5 + 100×2.5×5：按原始模型的模型倍率与补全倍率结算，而非兜底倍率 30 / 补全倍率 1。
	log := assertPricingConsumption(t, db, 3750, 1)
	if got := readPricingDetails(t, log, "billingDetails")["pricing_model_name"]; got != fallbackOriginModel {
		t.Fatalf("pricing_model_name=%v, want %s", got, fallbackOriginModel)
	}
}
