// Copyright 2026 The go-runtime Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package planner builds the plan that turns one schema into another.
package planner

import (
	"fmt"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/diff"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
	"github.com/tim-riep/go-runtime/rterr"
)

// Build compares cur and want and lets the dialect turn the changes into
// statements. Both schemas must be valid. A change of the base type of a
// field that cannot convert the stored values is rejected.
func Build(d dialect.Dialect, op plan.Operation, cur, want *model.Schema, pkgs []plan.PackageChange) (*plan.Plan, error) {
	changes := diff.Diff(cur, want)
	cp, wp := cur.Physical(), want.Physical()
	if err := checkTypeChanges(cp, wp, changes); err != nil {
		return nil, err
	}
	steps, err := d.PlanChanges(cp, wp, changes)
	if err != nil {
		return nil, err
	}
	if changes == nil {
		changes = []plan.Change{}
	}
	return &plan.Plan{Operation: op, Dialect: d.Name(), Packages: pkgs, Changes: changes, Steps: steps}, nil
}

// checkTypeChanges reports every column whose base type changes in a way
// that model.BaseType.ConvertsTo rejects. The databases would convert such
// values differently or not at all.
func checkTypeChanges(cur, want *model.Physical, changes []plan.Change) error {
	var errs rterr.List
	for _, ch := range changes {
		if ch.Kind != plan.AlterType {
			continue
		}
		cd := cur.Domain(cur.Tables[ch.Table].Field(ch.Column))
		wd := want.Domain(want.Tables[ch.Table].Field(ch.Column))
		if cd.Type.ConvertsTo(wd.Type) {
			continue
		}
		errs = append(errs, &rterr.ValidationError{Code: rterr.CodeTypeChange, Location: wd.Src.At("/type"),
			Object: "table " + ch.Table,
			Message: fmt.Sprintf("field %s cannot change from %s to %s: the stored values do not convert; "+
				"add a new field instead", ch.Column, cd.TypeString(), wd.TypeString())})
	}
	return errs.Err()
}
