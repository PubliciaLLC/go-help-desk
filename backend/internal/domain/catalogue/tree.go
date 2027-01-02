package catalogue

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
)

// Lister is what the tree is read through: the three lists of the category
// service, and nothing that edits. category.Service satisfies it, and so does
// the slice of it MCP holds.
type Lister interface {
	ListCategories(ctx context.Context, activeOnly bool) ([]category.Category, error)
	ListTypes(ctx context.Context, categoryID uuid.UUID, activeOnly bool) ([]category.Type, error)
	ListItems(ctx context.Context, typeID uuid.UUID, activeOnly bool) ([]category.Item, error)
}

// Resolver is a Lister that can also look one parent up, which the two
// single-parent lists (TypesOf, ItemsOf) need to tell a retired parent from an
// empty one.
type Resolver interface {
	Lister
	GetCategory(ctx context.Context, id uuid.UUID) (category.Category, error)
	GetType(ctx context.Context, id uuid.UUID) (category.Type, error)
}

// CategoryNode is a category with the types the caller may see under it, and
// TypeNode a type with its items. They marshal as the category or type itself
// with a "types" or "items" list added, which is the shape MCP list_categories
// has always returned. The lists are empty, never null.
type CategoryNode struct {
	category.Category
	Types []TypeNode `json:"types"`
}

type TypeNode struct {
	category.Type
	Items []category.Item `json:"items"`
}

// Depth is how many levels of the tree TreeFor returns. The zero value is every
// level the caller's Levels allow, so a caller that says nothing gets the whole
// tree; a smaller depth is for a surface that lists one level at a time.
type Depth int

const (
	DepthAll        Depth = iota // as deep as the caller's levels allow
	DepthCategories              // categories only
	DepthTypes                   // categories and their types
)

// TreeOpts is what a surface asks for beyond who is asking.
type TreeOpts struct {
	// IncludeInactive asks for retired nodes as well. It is honoured for staff
	// and administrators only (TreeFor's staff argument); for anyone else it is
	// ignored, not refused, as a refusal would say there is something to see.
	IncludeInactive bool
	Depth           Depth
}

// TreeFor is the Category > Type > Item tree one caller may see: the one
// function behind the three REST catalogue routes' top level and MCP
// list_categories (#711, H3-H5).
//
// lv is the caller's levels (Viewer.Levels) and staff whether they are staff or
// an administrator (Viewer.IsStaff); the viewer itself is not passed, so this
// package does not import it. A level the caller may not see is not read, and
// the node above it carries an empty list: the empty answer of a category with
// no children, so a refusal is not a different answer to learn from.
//
// Retired nodes are listed for staff who ask for them and for nobody else. Only
// active nodes are walked for anyone else, so nothing is ever offered under a
// retired parent: archiving does not cascade, and the walk skips the children
// of a retired node because it never reaches them.
func TreeFor(ctx context.Context, l Lister, lv Levels, staff bool, opts TreeOpts) ([]CategoryNode, error) {
	activeOnly := !(staff && opts.IncludeInactive)
	cats, err := l.ListCategories(ctx, activeOnly)
	if err != nil {
		return nil, err
	}
	out := make([]CategoryNode, 0, len(cats))
	for _, c := range cats {
		node := CategoryNode{Category: c, Types: []TypeNode{}}
		if lv.Types && opts.Depth != DepthCategories {
			types, err := l.ListTypes(ctx, c.ID, activeOnly)
			if err != nil {
				return nil, err
			}
			for _, ty := range types {
				tn := TypeNode{Type: ty, Items: []category.Item{}}
				if lv.Items && opts.Depth == DepthAll {
					if tn.Items, err = l.ListItems(ctx, ty.ID, activeOnly); err != nil {
						return nil, err
					}
					if tn.Items == nil {
						tn.Items = []category.Item{}
					}
				}
				node.Types = append(node.Types, tn)
			}
		}
		out = append(out, node)
	}
	return out, nil
}

// TypesOf is the types of one category for one caller: what GET
// /categories/{id}/types answers. Staff get every type; anyone else the active
// types of an active category. A category that does not exist reads as one with
// no types, so an unknown id is not told apart from an empty one; any other
// failure is returned, so the caller answers 500 and never serves the children
// of a parent it could not check.
func TypesOf(ctx context.Context, r Resolver, lv Levels, staff bool, categoryID uuid.UUID) ([]category.Type, error) {
	if !lv.Types {
		return []category.Type{}, nil
	}
	if !staff {
		active, err := categoryIsActive(ctx, r, categoryID)
		if err != nil || !active {
			return []category.Type{}, err
		}
	}
	types, err := r.ListTypes(ctx, categoryID, !staff)
	if err != nil {
		return nil, err
	}
	if types == nil {
		types = []category.Type{}
	}
	return types, nil
}

// ItemsOf is the items of one type for one caller: what GET
// /categories/{id}/types/{typeId}/items answers. The category in the path is
// not looked up; the type's own category is the one that counts. Items need
// both levels (an item hangs under a type). Otherwise as TypesOf: nothing under
// a retired type or a retired category for anyone but staff.
func ItemsOf(ctx context.Context, r Resolver, lv Levels, staff bool, typeID uuid.UUID) ([]category.Item, error) {
	if !lv.Types || !lv.Items {
		return []category.Item{}, nil
	}
	if !staff {
		tp, err := r.GetType(ctx, typeID)
		switch {
		case errors.Is(err, category.ErrNotFound):
			// No such type: the list below is empty.
		case err != nil:
			return nil, err
		default:
			active := tp.Active
			if active {
				if active, err = categoryIsActive(ctx, r, tp.CategoryID); err != nil {
					return nil, err
				}
			}
			if !active {
				return []category.Item{}, nil
			}
		}
	}
	items, err := r.ListItems(ctx, typeID, !staff)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []category.Item{}
	}
	return items, nil
}

// categoryIsActive is false only for a category that exists and is retired. One
// that does not exist reads as active: its list is empty anyway.
func categoryIsActive(ctx context.Context, r Resolver, id uuid.UUID) (bool, error) {
	c, err := r.GetCategory(ctx, id)
	if errors.Is(err, category.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return c.Active, nil
}
