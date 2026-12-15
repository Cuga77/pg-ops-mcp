package domain

import "context"

type SQLValidator interface {
	ValidateReadOnlySelect(sql string) error
}

type DBInspector interface {
	ExplainJSON(ctx context.Context, validatedSelectSQL string, analyze bool) (string, error)
	SlowQueries(ctx context.Context, minMeanMs float64, limit int) ([]SlowQuery, error)
	LocksAndBloat(ctx context.Context, minTxSec float64, limit int) (LocksAndBloatReport, error)
	SchemaOverview(ctx context.Context) (SchemaOverview, error)
}

type BrokerInspector interface {
	InspectLag(ctx context.Context, streamFilter string) (BrokerLagReport, error)
}
