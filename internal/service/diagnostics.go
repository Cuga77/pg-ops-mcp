package service

import (
	"context"
	"encoding/json"
	"errors"

	"pg-ops-mcp/internal/domain"
)

var ErrNoBroker = errors.New("broker is not configured")

type DiagnosticsService struct {
	validator  domain.SQLValidator
	db         domain.DBInspector
	broker     domain.BrokerInspector
	explainSem chan struct{}
}

func NewDiagnosticsService(validator domain.SQLValidator, db domain.DBInspector, broker domain.BrokerInspector, maxConcurrentExplains int) *DiagnosticsService {
	return &DiagnosticsService{validator: validator, db: db, broker: broker, explainSem: make(chan struct{}, max(1, maxConcurrentExplains))}
}

func (s *DiagnosticsService) HasBroker() bool { return s.broker != nil }

func (s *DiagnosticsService) ExplainQuery(ctx context.Context, sql string, analyze bool) (json.RawMessage, error) {
	select {
	case s.explainSem <- struct{}{}:
		defer func() { <-s.explainSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.validator.ValidateReadOnlySelect(sql); err != nil {
		return nil, err
	}
	plan, err := s.db.ExplainJSON(ctx, sql, analyze)
	if err != nil {
		return nil, err
	}
	if len(plan) > 2<<20 {
		return nil, errors.New("plan exceeds processing limit")
	}
	return json.RawMessage(plan), nil
}

func (s *DiagnosticsService) InspectSlowQueries(ctx context.Context, minMeanMs float64, limit int) ([]domain.SlowQuery, error) {
	return s.db.SlowQueries(ctx, minMeanMs, limit)
}

func (s *DiagnosticsService) CheckLocksAndBloat(ctx context.Context, minTxSec float64, limit int) (domain.LocksAndBloatReport, error) {
	return s.db.LocksAndBloat(ctx, minTxSec, limit)
}

func (s *DiagnosticsService) InspectBrokerLag(ctx context.Context, filter string) (domain.BrokerLagReport, error) {
	if !s.HasBroker() {
		return domain.BrokerLagReport{}, ErrNoBroker
	}
	return s.broker.InspectLag(ctx, filter)
}

func (s *DiagnosticsService) GetSchemaOverview(ctx context.Context) (domain.SchemaOverview, error) {
	return s.db.SchemaOverview(ctx)
}
