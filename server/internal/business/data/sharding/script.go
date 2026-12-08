package sharding

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const maxScriptBytes = 32 << 10

// Value is a validated query literal in the declared field's type.
type Value struct{ Type, Text string }

type Scripts struct {
	mu       sync.Mutex
	compiled map[string]*starlark.Function
}

// Compile prepares the same route function used by publication, preview, and queries.
// Frozen module globals allow the function to be reused by independent queries.
func (s *Scripts) Compile(script string) (*starlark.Function, error) {
	if len(script) == 0 || len(script) > maxScriptBytes {
		return nil, fmt.Errorf("enter a Starlark route function up to %d bytes", maxScriptBytes)
	}
	s.mu.Lock()
	cached := s.compiled[script]
	s.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	_, program, err := starlark.SourceProgramOptions(&syntax.FileOptions{}, "route.star", script, func(string) bool { return false })
	if err != nil {
		return nil, err
	}
	if program.NumLoads() != 0 {
		return nil, fmt.Errorf("route scripts must be self-contained")
	}
	module, err := program.Init(thread(), nil)
	if err != nil {
		return nil, err
	}
	route, ok := module["route"].(*starlark.Function)
	if !ok || (route.NumParams() != 1 && route.NumParams() != 2) || route.HasVarargs() || route.HasKwargs() || route.NumKwonlyParams() != 0 {
		return nil, fmt.Errorf("define a route function as def route(table, keys)")
	}
	module.Freeze()
	s.mu.Lock()
	if s.compiled == nil || len(s.compiled) >= 128 {
		s.compiled = make(map[string]*starlark.Function)
	}
	s.compiled[script] = route
	s.mu.Unlock()
	return route, nil
}

func thread() *starlark.Thread {
	worker := &starlark.Thread{Name: "dataset route", Print: func(*starlark.Thread, string) {}}
	worker.SetMaxExecutionSteps(10_000)
	return worker
}

// Resolve runs the route with ordinary Starlark values and resolves its returned coordinates
// against the exact leaf tables published with the dataset.
func Resolve(ctx context.Context, route *starlark.Function, table string, keys []string, values map[string]Value, allowed []domain.ShardTable) (domain.ShardTable, error) {
	input := starlark.NewDict(len(keys))
	for _, key := range keys {
		value, found := values[key]
		if !found {
			return domain.ShardTable{}, fmt.Errorf("provide a value for shard key %q", key)
		}
		typed, err := scriptValue(value)
		if err != nil {
			return domain.ShardTable{}, fmt.Errorf("shard key %q: %w", key, err)
		}
		if err := input.SetKey(starlark.String(key), typed); err != nil {
			return domain.ShardTable{}, err
		}
	}
	input.Freeze()
	worker := thread()
	stop := context.AfterFunc(ctx, func() { worker.Cancel("query canceled") })
	defer stop()
	args := starlark.Tuple{input}
	if route.NumParams() == 2 {
		args = starlark.Tuple{starlark.String(table), input}
	}
	value, err := starlark.Call(worker, route, args, nil)
	if ctx.Err() != nil {
		return domain.ShardTable{}, ctx.Err()
	}
	if err != nil {
		return domain.ShardTable{}, err
	}
	address, err := coordinates(value)
	if err != nil {
		return domain.ShardTable{}, err
	}
	for _, target := range allowed {
		if target.ShardCoordinate == address {
			return target, nil
		}
	}
	return domain.ShardTable{}, fmt.Errorf("route selected %q, which is outside the logical table's allowlist",
		strings.Join([]string{address.DataSource, address.Catalog, address.Database, address.Schema, address.Table}, "/"))
}

func scriptValue(value Value) (starlark.Value, error) {
	if len(value.Text) > 4096 {
		return nil, fmt.Errorf("the value is too long")
	}
	switch value.Type {
	case datasource.TypeNumber:
		if len(value.Text) > 256 {
			return nil, fmt.Errorf("enter a number up to 256 characters")
		}
		if index := strings.IndexAny(value.Text, "eE"); index >= 0 {
			exponent, err := strconv.Atoi(value.Text[index+1:])
			if err != nil || exponent < -1024 || exponent > 1024 {
				return nil, fmt.Errorf("the numeric exponent is outside the supported range")
			}
		}
		if integer, ok := new(big.Int).SetString(value.Text, 10); ok {
			return starlark.MakeBigInt(integer), nil
		}
		number, err := strconv.ParseFloat(value.Text, 64)
		if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
			return nil, fmt.Errorf("enter a finite number")
		}
		// Decimal spellings such as 37.0 and 37e0 should route identically to 37.
		if exact, ok := new(big.Rat).SetString(value.Text); ok && exact.IsInt() {
			return starlark.MakeBigInt(exact.Num()), nil
		}
		return starlark.Float(number), nil
	case datasource.TypeBoolean:
		if value.Text == "true" || value.Text == "false" {
			return starlark.Bool(value.Text == "true"), nil
		}
		return nil, fmt.Errorf("enter true or false")
	default:
		return starlark.String(value.Text), nil
	}
}

func coordinates(value starlark.Value) (domain.ShardCoordinate, error) {
	var address domain.ShardCoordinate
	dict, ok := value.(*starlark.Dict)
	if !ok {
		return address, fmt.Errorf("route must return a dictionary describing one table")
	}
	fields := map[string]*string{
		"datasource": &address.DataSource, "database": &address.Database, "schema": &address.Schema,
		"catalog": &address.Catalog, "table": &address.Table,
	}
	for _, pair := range dict.Items() {
		key, _ := starlark.AsString(pair[0])
		field, known := fields[key]
		text, stringValue := starlark.AsString(pair[1])
		if !known || !stringValue || len(text) > 256 {
			return address, fmt.Errorf("route must return string fields datasource, database, table and optional catalog and schema")
		}
		*field = text
	}
	if address.DataSource == "" || address.Database == "" || address.Table == "" {
		return address, fmt.Errorf("route must return datasource, database and table")
	}
	return address, nil
}
