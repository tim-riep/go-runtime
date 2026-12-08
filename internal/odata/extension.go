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

package odata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/tim-riep/go-runtime/model"
)

// The metadata in the structure /TRBASE/ODATA_METADATA, in the JSON format
// of rt run: absent values are null, lists never. Members that may be
// null are Optional or pointers, so that null and "" stay apart; the
// others are required and reject null.
type (
	vmMetadata struct {
		PackageID     required[string]          `json:"PACKAGE_ID"`
		ServiceName   required[string]          `json:"SERVICE_NAME"`
		Language      required[string]          `json:"LANGUAGE"`
		Namespace     required[string]          `json:"NAMESPACE"`
		EntitySets    required[[]vmEntitySet]   `json:"ENTITY_SETS"`
		EntityTypes   required[[]vmEntityType]  `json:"ENTITY_TYPES"`
		ComplexTypes  required[[]vmComplexType] `json:"COMPLEX_TYPES"`
		Actions       required[[]vmAction]      `json:"ACTIONS"`
		ActionImports required[[]vmImport]      `json:"ACTION_IMPORTS"`
		Annotations   required[[]vmAnnotation]  `json:"ANNOTATIONS"`
		References    required[[]vmReference]   `json:"REFERENCES"`
	}
	vmEntitySet struct {
		Name          required[string]      `json:"NAME"`
		EntityType    required[string]      `json:"ENTITY_TYPE"`
		TechnicalName required[string]      `json:"TECHNICAL_NAME"`
		Bindings      required[[]vmBinding] `json:"BINDINGS"`
	}
	vmBinding struct {
		Path   required[string] `json:"PATH"`
		Target required[string] `json:"TARGET"`
	}
	vmEntityType struct {
		Name          required[string]             `json:"NAME"`
		TechnicalName required[string]             `json:"TECHNICAL_NAME"`
		Key           required[[]required[string]] `json:"KEY"`
		Properties    required[[]vmProperty]       `json:"PROPERTIES"`
		Navigations   required[[]vmNavigation]     `json:"NAVIGATIONS"`
	}
	vmComplexType struct {
		Name          required[string]       `json:"NAME"`
		TechnicalName required[string]       `json:"TECHNICAL_NAME"`
		Properties    required[[]vmProperty] `json:"PROPERTIES"`
	}
	vmProperty struct {
		Name          required[string]       `json:"NAME"`
		TechnicalName model.Optional[string] `json:"TECHNICAL_NAME"`
		Type          required[string]       `json:"TYPE"`
		Nullable      required[bool]         `json:"NULLABLE"`
		MaxLength     model.Optional[int64]  `json:"MAX_LENGTH"`
		Precision     model.Optional[int64]  `json:"PRECISION"`
		Scale         model.Optional[int64]  `json:"SCALE"`
	}
	vmNavigation struct {
		Name           required[string]         `json:"NAME"`
		Type           required[string]         `json:"TYPE"`
		Nullable       required[bool]           `json:"NULLABLE"`
		Partner        model.Optional[string]   `json:"PARTNER"`
		ContainsTarget required[bool]           `json:"CONTAINS_TARGET"`
		Constraints    required[[]vmConstraint] `json:"CONSTRAINTS"`
	}
	vmConstraint struct {
		Property           required[string] `json:"PROPERTY"`
		ReferencedProperty required[string] `json:"REFERENCED_PROPERTY"`
	}
	vmAction struct {
		Name           required[string]       `json:"NAME"`
		TechnicalName  required[string]       `json:"TECHNICAL_NAME"`
		BoundTo        model.Optional[string] `json:"BOUND_TO"`
		Parameters     required[[]vmProperty] `json:"PARAMETERS"`
		ReturnType     model.Optional[string] `json:"RETURN_TYPE"`
		ReturnNullable required[bool]         `json:"RETURN_NULLABLE"`
		EntitySetPath  model.Optional[string] `json:"ENTITY_SET_PATH"`
	}
	vmImport struct {
		Name      required[string]       `json:"NAME"`
		Action    required[string]       `json:"ACTION"`
		EntitySet model.Optional[string] `json:"ENTITY_SET"`
	}
	vmAnnotation struct {
		Target    required[string]       `json:"TARGET"`
		Term      required[string]       `json:"TERM"`
		Qualifier model.Optional[string] `json:"QUALIFIER"`
		Origin    model.Optional[string] `json:"ORIGIN"`
		Value     required[[]vmValue]    `json:"VALUE"`
	}
	vmValue struct {
		ID     required[int64]        `json:"ID"`
		Parent *int64                 `json:"PARENT"`
		Member *string                `json:"MEMBER"`
		Kind   required[string]       `json:"KIND"`
		Text   *string                `json:"TEXT"`
		Type   model.Optional[string] `json:"TYPE"`
	}
	vmReference struct {
		URI       required[string]       `json:"URI"`
		Namespace required[string]       `json:"NAMESPACE"`
		Alias     model.Optional[string] `json:"ALIAS"`
	}
)

// required is a member of a structure that always has a value. Reading
// null is an error, which encoding/json completes with the path of the
// member; it never becomes the zero value.
type required[T any] struct{ v T }

func req[T any](v T) required[T] { return required[T]{v: v} }

// MarshalJSON writes the value.
func (r required[T]) MarshalJSON() ([]byte, error) { return json.Marshal(r.v) }

// UnmarshalJSON reads the value and rejects null.
func (r *required[T]) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return &json.UnmarshalTypeError{Value: "null", Type: reflect.TypeFor[T]()}
	}
	return json.Unmarshal(b, &r.v)
}

func vmProperties(ps []MetaProperty) required[[]vmProperty] {
	out := []vmProperty{}
	for _, p := range ps {
		out = append(out, vmProperty{Name: req(p.Name), TechnicalName: p.TechnicalName, Type: req(p.Type), Nullable: req(p.Nullable),
			MaxLength: p.MaxLength, Precision: p.Precision, Scale: p.Scale})
	}
	return req(out)
}

func metaProperties(ps required[[]vmProperty]) []MetaProperty {
	out := []MetaProperty{}
	for _, p := range ps.v {
		out = append(out, MetaProperty{Name: p.Name.v, TechnicalName: p.TechnicalName, Type: p.Type.v, Nullable: p.Nullable.v,
			MaxLength: p.MaxLength, Precision: p.Precision, Scale: p.Scale})
	}
	return out
}

// Encode returns the metadata as value of /TRBASE/ODATA_METADATA in the
// JSON format of rt run. Values of annotations become flat trees of nodes.
func (md *Metadata) Encode() json.RawMessage {
	v := vmMetadata{PackageID: req(string(md.Package)), ServiceName: req(md.Service), Language: req(md.Language), Namespace: req(md.Namespace)}
	sets := []vmEntitySet{}
	for _, s := range md.EntitySets {
		bs := []vmBinding{}
		for _, b := range s.Bindings {
			bs = append(bs, vmBinding{Path: req(b.Path), Target: req(b.Target)})
		}
		sets = append(sets, vmEntitySet{Name: req(s.Name), EntityType: req(s.EntityType), TechnicalName: req(s.TechnicalName), Bindings: req(bs)})
	}
	v.EntitySets = req(sets)
	types := []vmEntityType{}
	for _, t := range md.EntityTypes {
		key := []required[string]{}
		for _, k := range t.Key {
			key = append(key, req(k))
		}
		navs := []vmNavigation{}
		for _, n := range t.Navigations {
			cs := []vmConstraint{}
			for _, c := range n.Constraints {
				cs = append(cs, vmConstraint{Property: req(c.Property), ReferencedProperty: req(c.ReferencedProperty)})
			}
			navs = append(navs, vmNavigation{Name: req(n.Name), Type: req(n.Type), Nullable: req(n.Nullable), Partner: n.Partner,
				ContainsTarget: req(n.ContainsTarget), Constraints: req(cs)})
		}
		types = append(types, vmEntityType{Name: req(t.Name), TechnicalName: req(t.TechnicalName), Key: req(key), Properties: vmProperties(t.Properties),
			Navigations: req(navs)})
	}
	v.EntityTypes = req(types)
	complexTypes := []vmComplexType{}
	for _, t := range md.ComplexTypes {
		complexTypes = append(complexTypes, vmComplexType{Name: req(t.Name), TechnicalName: req(t.TechnicalName), Properties: vmProperties(t.Properties)})
	}
	v.ComplexTypes = req(complexTypes)
	actions := []vmAction{}
	for _, a := range md.Actions {
		actions = append(actions, vmAction{Name: req(a.Name), TechnicalName: req(a.TechnicalName), BoundTo: a.BoundTo, Parameters: vmProperties(a.Parameters),
			ReturnType: a.ReturnType, ReturnNullable: req(a.ReturnNullable), EntitySetPath: a.EntitySetPath})
	}
	v.Actions = req(actions)
	imports := []vmImport{}
	for _, a := range md.ActionImports {
		imports = append(imports, vmImport{Name: req(a.Name), Action: req(a.Action), EntitySet: a.EntitySet})
	}
	v.ActionImports = req(imports)
	anns := []vmAnnotation{}
	for _, a := range md.Annotations {
		nodes := []vmValue{}
		flatten(a.Value, nil, nil, &nodes)
		anns = append(anns, vmAnnotation{Target: req(a.Target), Term: req(a.Term), Qualifier: a.Qualifier, Origin: a.Origin, Value: req(nodes)})
	}
	v.Annotations = req(anns)
	refs := []vmReference{}
	for _, r := range md.References {
		refs = append(refs, vmReference{URI: req(r.URI), Namespace: req(r.Namespace), Alias: r.Alias})
	}
	v.References = req(refs)
	out, _ := json.Marshal(v)
	return out
}

// kindName returns the name of the fixed value of /TRBASE/ODATA_VALUE_KIND
// of a kind, which code and the JSON format of rt run use: dateTimeOffset
// becomes DATE_TIME_OFFSET.
func kindName(kind string) string {
	var b strings.Builder
	for i, r := range kind {
		if r >= 'A' && r <= 'Z' && i > 0 {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return strings.ToUpper(b.String())
}

// kindOf returns the kind of the name of a fixed value.
func kindOf(name string) (string, bool) {
	for _, k := range ValueKinds {
		if kindName(k) == name {
			return k, true
		}
	}
	return "", false
}

// flatten appends the nodes of a value: the node itself, then its items
// or members.
func flatten(v Value, parent *int64, member *string, out *[]vmValue) {
	id := int64(len(*out) + 1)
	n := vmValue{ID: req(id), Parent: parent, Member: member, Kind: req(kindName(v.Kind)), Type: v.Type}
	if v.Kind != KindCollection && v.Kind != KindRecord && v.Kind != KindNull {
		text := v.Text
		n.Text = &text
	}
	*out = append(*out, n)
	for _, it := range v.Items {
		flatten(it, &id, nil, out)
	}
	for _, m := range v.Members {
		name := m.Name
		flatten(m.Value, &id, &name, out)
	}
}

// DecodeMetadata reads metadata returned by an extension. It rejects null
// in members that always have a value and checks the trees of values of
// annotations.
func DecodeMetadata(raw json.RawMessage) (*Metadata, error) {
	var v vmMetadata
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	md := &Metadata{Package: model.PackageID(v.PackageID.v), Service: v.ServiceName.v, Language: v.Language.v, Namespace: v.Namespace.v}
	for _, s := range v.EntitySets.v {
		es := MetaEntitySet{Name: s.Name.v, EntityType: s.EntityType.v, TechnicalName: s.TechnicalName.v}
		for _, b := range s.Bindings.v {
			es.Bindings = append(es.Bindings, Binding{Path: b.Path.v, Target: b.Target.v})
		}
		md.EntitySets = append(md.EntitySets, es)
	}
	for _, t := range v.EntityTypes.v {
		et := MetaEntityType{Name: t.Name.v, TechnicalName: t.TechnicalName.v, Properties: metaProperties(t.Properties)}
		for _, k := range t.Key.v {
			et.Key = append(et.Key, k.v)
		}
		for _, n := range t.Navigations.v {
			nav := MetaNavigation{Name: n.Name.v, Type: n.Type.v, Nullable: n.Nullable.v, Partner: n.Partner, ContainsTarget: n.ContainsTarget.v}
			for _, c := range n.Constraints.v {
				nav.Constraints = append(nav.Constraints, Constraint{Property: c.Property.v, ReferencedProperty: c.ReferencedProperty.v})
			}
			et.Navigations = append(et.Navigations, nav)
		}
		md.EntityTypes = append(md.EntityTypes, et)
	}
	for _, t := range v.ComplexTypes.v {
		md.ComplexTypes = append(md.ComplexTypes, MetaComplexType{Name: t.Name.v, TechnicalName: t.TechnicalName.v, Properties: metaProperties(t.Properties)})
	}
	for _, a := range v.Actions.v {
		md.Actions = append(md.Actions, MetaAction{Name: a.Name.v, TechnicalName: a.TechnicalName.v, BoundTo: a.BoundTo, Parameters: metaProperties(a.Parameters),
			ReturnType: a.ReturnType, ReturnNullable: a.ReturnNullable.v, EntitySetPath: a.EntitySetPath})
	}
	for _, a := range v.ActionImports.v {
		md.ActionImports = append(md.ActionImports, MetaActionImport{Name: a.Name.v, Action: a.Action.v, EntitySet: a.EntitySet})
	}
	for i, a := range v.Annotations.v {
		val, err := unflatten(a.Value.v)
		if err != nil {
			return nil, fmt.Errorf("the value of annotation %d (%s of %s): %w", i+1, a.Term.v, a.Target.v, err)
		}
		md.Annotations = append(md.Annotations, Annotation{Target: a.Target.v, Term: a.Term.v, Qualifier: a.Qualifier, Origin: a.Origin, Value: val})
	}
	for _, r := range v.References.v {
		md.References = append(md.References, Reference{URI: r.URI.v, Namespace: r.Namespace.v, Alias: r.Alias})
	}
	return md, nil
}

// unflatten builds a value from its nodes: exactly one root; items of
// collections have no member, members of records have one; simple values
// have a text and no children.
func unflatten(nodes []vmValue) (Value, error) {
	byID := map[int64]*vmValue{}
	children := map[int64][]*vmValue{}
	var root *vmValue
	for i := range nodes {
		n := &nodes[i]
		if _, ok := byID[n.ID.v]; ok {
			return Value{}, fmt.Errorf("the node %d appears twice", n.ID.v)
		}
		byID[n.ID.v] = n
		kind, ok := kindOf(n.Kind.v)
		if !ok {
			return Value{}, fmt.Errorf("the node %d has the unknown kind %q", n.ID.v, n.Kind.v)
		}
		n.Kind.v = kind
		if n.Parent == nil {
			if root != nil {
				return Value{}, fmt.Errorf("the value has the roots %d and %d", root.ID.v, n.ID.v)
			}
			root = n
		}
	}
	if root == nil {
		return Value{}, fmt.Errorf("the value has no root")
	}
	for i := range nodes {
		n := &nodes[i]
		if n.Parent == nil {
			continue
		}
		p, ok := byID[*n.Parent]
		if !ok {
			return Value{}, fmt.Errorf("the parent %d of node %d does not exist", *n.Parent, n.ID.v)
		}
		switch {
		case p.Kind.v == KindCollection && n.Member != nil:
			return Value{}, fmt.Errorf("the item %d of a collection has a member name", n.ID.v)
		case p.Kind.v == KindRecord && n.Member == nil:
			return Value{}, fmt.Errorf("the member %d of a record has no name", n.ID.v)
		case p.Kind.v != KindCollection && p.Kind.v != KindRecord:
			return Value{}, fmt.Errorf("the node %d is a %s and has no children", p.ID.v, p.Kind.v)
		}
		children[p.ID.v] = append(children[p.ID.v], n)
	}
	seen := map[int64]bool{}
	var build func(n *vmValue) (Value, error)
	build = func(n *vmValue) (Value, error) {
		if seen[n.ID.v] {
			return Value{}, fmt.Errorf("the node %d is its own ancestor", n.ID.v)
		}
		seen[n.ID.v] = true
		v := Value{Kind: n.Kind.v, Type: n.Type}
		switch n.Kind.v {
		case KindCollection, KindRecord, KindNull:
			if n.Text != nil {
				return Value{}, fmt.Errorf("the %s %d has a text", n.Kind.v, n.ID.v)
			}
		default:
			if n.Text == nil {
				return Value{}, fmt.Errorf("the %s %d has no text", n.Kind.v, n.ID.v)
			}
			v.Text = *n.Text
		}
		for _, c := range children[n.ID.v] {
			cv, err := build(c)
			if err != nil {
				return Value{}, err
			}
			if n.Kind.v == KindCollection {
				v.Items = append(v.Items, cv)
			} else {
				v.Members = append(v.Members, Member{Name: *c.Member, Value: cv})
			}
		}
		return v, nil
	}
	v, err := build(root)
	if err != nil {
		return Value{}, err
	}
	if len(seen) != len(nodes) {
		return Value{}, fmt.Errorf("%d nodes are not part of the value", len(nodes)-len(seen))
	}
	return v, nil
}

// structureOf returns everything of metadata that extensions may not
// change.
func structureOf(md *Metadata) Metadata {
	return Metadata{Package: md.Package, Service: md.Service, Language: md.Language, Namespace: md.Namespace, EntitySets: md.EntitySets,
		EntityTypes: md.EntityTypes, ComplexTypes: md.ComplexTypes, Actions: md.Actions, ActionImports: md.ActionImports}
}

// annotationKey identifies an annotation; an annotation without qualifier
// differs from every one with a qualifier.
func annotationKey(a Annotation) string {
	key := a.Target + "\x00" + a.Term
	if q, ok := a.Qualifier.Get(); ok {
		key += "\x00#" + q
	}
	return key
}

// checkEmptyNames rejects qualifiers, aliases and types of records that
// are the empty string: each is null or a name.
func checkEmptyNames(md *Metadata) error {
	for _, r := range md.References {
		if r.Alias == model.Some("") {
			return fmt.Errorf("the reference to %s has the empty alias; the alias is null or a name", r.Namespace)
		}
	}
	for _, a := range md.Annotations {
		if a.Qualifier == model.Some("") {
			return fmt.Errorf("the annotation %s of %s has the empty qualifier; the qualifier is null or a name", a.Term, a.Target)
		}
		if emptyType(a.Value) {
			return fmt.Errorf("the annotation %s of %s has a record with the empty type; the type is null or a qualified name", a.Term, a.Target)
		}
	}
	return nil
}

// emptyType reports whether a value contains a node whose type is the
// empty string.
func emptyType(v Value) bool {
	if v.Type == model.Some("") {
		return true
	}
	for _, it := range v.Items {
		if emptyType(it) {
			return true
		}
	}
	for _, m := range v.Members {
		if emptyType(m.Value) {
			return true
		}
	}
	return false
}

// CheckExtension checks the metadata an extension returned against what
// it got: the structure is the same, references were only added,
// protected annotations of the kernel are unchanged and none were added,
// every annotation has a target of the metadata and a term of a
// referenced vocabulary, and qualifiers, aliases and types of records are
// null or names, never empty. It marks annotations the extension added or
// changed with origin.
func CheckExtension(before, after *Metadata, origin string) error {
	if !reflect.DeepEqual(structureOf(before), structureOf(after)) {
		return fmt.Errorf("it changed the structure of the metadata: %s", structureDiff(before, after))
	}
	if err := checkEmptyNames(after); err != nil {
		return err
	}
	refs := map[string]Reference{}
	for _, r := range after.References {
		refs[r.Namespace] = r
	}
	for _, r := range before.References {
		if refs[r.Namespace] != r {
			return fmt.Errorf("it changed or removed the reference to %s; extensions only add references", r.Namespace)
		}
	}
	old := map[string]Annotation{}
	for _, a := range before.Annotations {
		old[annotationKey(a)] = a
	}
	targets := after.targets()
	kept := map[string]bool{}
	for i := range after.Annotations {
		a := &after.Annotations[i]
		key := annotationKey(*a)
		prev, had := old[key]
		kept[key] = true
		if had && reflect.DeepEqual(prev.Value, a.Value) {
			a.Origin = prev.Origin
			continue
		}
		if Protected(a.Term) {
			if had {
				return fmt.Errorf("it changed %s of %s, which the kernel derives from the business object", a.Term, a.Target)
			}
			return fmt.Errorf("it added %s to %s, which only the kernel derives from the business object", a.Term, a.Target)
		}
		if !targets[a.Target] {
			return fmt.Errorf("the annotation %s has the target %s, which the metadata do not have", a.Term, a.Target)
		}
		alias, _, ok := strings.Cut(a.Term, ".")
		if !ok || !after.referenced(a.Term[:strings.LastIndex(a.Term, ".")]) && !after.referenced(alias) {
			return fmt.Errorf("the term %s belongs to no referenced vocabulary; add a reference with its namespace and alias", a.Term)
		}
		a.Origin = model.Some(origin)
	}
	for _, a := range before.Annotations {
		if !kept[annotationKey(a)] && Protected(a.Term) {
			return fmt.Errorf("it removed %s of %s, which the kernel derives from the business object and the service enforces", a.Term, a.Target)
		}
	}
	return nil
}

// referenced reports whether a namespace or alias is referenced.
func (md *Metadata) referenced(name string) bool {
	for _, r := range md.References {
		if r.Namespace == name || r.Alias == model.Some(name) {
			return true
		}
	}
	return false
}

// targets returns the paths extensions may annotate: the container, its
// entity sets and action imports, the types with their properties and
// navigations, and the actions.
func (md *Metadata) targets() map[string]bool {
	out := map[string]bool{md.Container(): true}
	for _, s := range md.EntitySets {
		out[md.Container()+"/"+s.Name] = true
	}
	for _, a := range md.ActionImports {
		out[md.Container()+"/"+a.Name] = true
	}
	for _, t := range md.EntityTypes {
		out[md.Qualified(t.Name)] = true
		for _, p := range t.Properties {
			out[md.Qualified(t.Name)+"/"+p.Name] = true
		}
		for _, n := range t.Navigations {
			out[md.Qualified(t.Name)+"/"+n.Name] = true
		}
	}
	for _, t := range md.ComplexTypes {
		out[md.Qualified(t.Name)] = true
		for _, p := range t.Properties {
			out[md.Qualified(t.Name)+"/"+p.Name] = true
		}
	}
	for _, a := range md.Actions {
		out[md.Qualified(a.Name)] = true
	}
	return out
}

// structureDiff names the first part of the structure that differs.
func structureDiff(a, b *Metadata) string {
	sa, sb := structureOf(a), structureOf(b)
	va, vb := reflect.ValueOf(sa), reflect.ValueOf(sb)
	for i := 0; i < va.NumField(); i++ {
		if !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
			return strings.ToLower(va.Type().Field(i).Name) + " differ"
		}
	}
	return "unknown"
}
