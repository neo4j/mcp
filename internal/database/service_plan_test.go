// Copyright (c) "Neo4j"
// Neo4j Sweden AB [http://neo4j.com]

package database

import (
	"testing"

	"github.com/neo4j/neo4j-go-driver/v6/neo4j"
	"github.com/stretchr/testify/assert"
)

type stubPlan struct {
	operator string
	children []neo4j.Plan
}

func (p stubPlan) Operator() string          { return p.operator }
func (p stubPlan) Arguments() map[string]any { return nil }
func (p stubPlan) Identifiers() []string     { return nil }
func (p stubPlan) Children() []neo4j.Plan    { return p.children }

func newPlan(operator string, children ...neo4j.Plan) neo4j.Plan {
	return stubPlan{operator: operator, children: children}
}

func TestPlanContainsOperator(t *testing.T) {
	tests := []struct {
		name string
		plan neo4j.Plan
		want bool
	}{
		{
			name: "nil plan",
			plan: nil,
			want: false,
		},
		{
			name: "match at the top level",
			plan: newPlan("TerminateTransactions"),
			want: true,
		},
		{
			// EXPLAIN TERMINATE TRANSACTIONS 'x': ProduceResults -> TerminateTransactions
			name: "match in a direct child",
			plan: newPlan("ProduceResults", newPlan("TerminateTransactions")),
			want: true,
		},
		{
			// SHOW TRANSACTIONS ... TERMINATE TRANSACTIONS: the operator is nested under Apply
			name: "match in a deeply nested child",
			plan: newPlan("ProduceResults",
				newPlan("Apply",
					newPlan("Filter", newPlan("ShowTransactions")),
					newPlan("TerminateTransactions"))),
			want: true,
		},
		{
			name: "database suffix is ignored",
			plan: newPlan("ProduceResults@neo4j", newPlan("TerminateTransactions@neo4j")),
			want: true,
		},
		{
			name: "database suffix of a non-default database is ignored",
			plan: newPlan("ProduceResults@mydb", newPlan("TerminateTransactions@mydb")),
			want: true,
		},
		{
			name: "match is case-insensitive",
			plan: newPlan("ProduceResults@neo4j", newPlan("terminatetransactions@neo4j")),
			want: true,
		},
		{
			name: "no match: SHOW TRANSACTIONS without terminate",
			plan: newPlan("ProduceResults@neo4j", newPlan("ShowTransactions@neo4j")),
			want: false,
		},
		{
			name: "no match: regular read query",
			plan: newPlan("ProduceResults@neo4j", newPlan("Limit@neo4j", newPlan("AllNodesScan@neo4j"))),
			want: false,
		},
		{
			name: "no match: operator that only contains the target as a substring",
			plan: newPlan("ProduceResults@neo4j", newPlan("NotTerminateTransactionsAtAll@neo4j")),
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, planContainsOperator(tt.plan, terminateTransactionsOperator))
		})
	}
}
