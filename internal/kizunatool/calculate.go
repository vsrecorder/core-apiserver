package kizunatool

import (
	"github.com/vsrecorder/core-apiserver/internal/domain/entity"
)

// Result はデッキ1つぶんの、きずなLv.の算出結果。
type Result struct {
	User   *User
	Deck   *Deck
	Kizuna *entity.KizunaDeck
	// Params は算出に使った調整値
	Params *entity.KizunaParams
}

// Calculate は調整値 params で全デッキのきずなLv.を計算し直す。
// 並びはファイルの並び（ユーザー順、その中はデッキの登録順）のまま。
func (e *Export) Calculate(params *entity.KizunaParams) []*Result {
	ret := make([]*Result, 0, e.DeckCount())
	for _, u := range e.Users {
		aggregates := make([]*entity.KizunaDeckAggregate, 0, len(u.Decks))
		for _, d := range u.Decks {
			aggregates = append(aggregates, d.Aggregate.Entity(d.Id))
		}

		decks := entity.CalculateKizunaWithParams(aggregates, params)
		for i, d := range u.Decks {
			ret = append(ret, &Result{User: u, Deck: d, Kizuna: decks[i], Params: params})
		}
	}
	return ret
}

// Stored は書き出し時（本番）のきずなLv.をそのまま Result にする。
func (e *Export) Stored() []*Result {
	params := e.Params
	if params == nil {
		params = entity.DefaultKizunaParams()
	}

	ret := make([]*Result, 0, e.DeckCount())
	for _, u := range e.Users {
		for _, d := range u.Decks {
			metrics := make([]*entity.KizunaMetric, 0, len(entity.KizunaMetricKeys))
			for _, key := range entity.KizunaMetricKeys {
				m := d.Metrics[key]
				metrics = append(metrics, &entity.KizunaMetric{
					Key:       key,
					Weight:    params.Weights[key],
					Value:     m.Value,
					Points:    m.Points,
					MaxPoints: m.MaxPoints,
				})
			}
			ret = append(ret, &Result{
				User:   u,
				Deck:   d,
				Kizuna: &entity.KizunaDeck{DeckId: d.Id, Level: d.Level, Metrics: metrics},
				Params: params,
			})
		}
	}
	return ret
}

// TopStage は算出に使った調整値でいちばん格の高い舞台。
func (r *Result) TopStage() (entity.KizunaStageKind, bool) {
	return r.Deck.Aggregate.TopStage(r.Params)
}

// Metric は指定した指標の結果を返す。無ければ nil。
func (r *Result) Metric(key entity.KizunaMetricKey) *entity.KizunaMetric {
	for _, m := range r.Kizuna.Metrics {
		if m.Key == key {
			return m
		}
	}
	return nil
}
