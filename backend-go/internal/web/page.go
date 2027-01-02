package web

import (
	"math"
	"net/http"
	"strconv"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Page is the part of a list that a request asks for.
type Page struct{ Number, Size int }

func (p Page) Offset() int64 { return int64(p.Number) * int64(p.Size) }

// ReadPage reads the query parameters page and size. A request without size gets the usual one.
func ReadPage(r *http.Request, usual, most int) (Page, error) {
	p := Page{Size: usual}
	if err := Int(r, "page", &p.Number); err != nil {
		return p, err
	}
	if err := Int(r, "size", &p.Size); err != nil {
		return p, err
	}
	check := problem.Check{Query: true}
	p.Check(&check, most)
	return p, check.Err()
}

// Check wants values that are allowed, for the method Validate of an Input.
func (p *Page) Check(c *problem.Check, most int) {
	c.Range("page", &p.Number, 0, math.MaxInt32, "must be greater than or equal to 0", "")
	c.Range("size", &p.Size, 1, most, "must be greater than or equal to 1", "must be less than or equal to "+strconv.Itoa(most))
}

// PageOf is a part of a list that has TotalElements.
//
//openapi:schema PageResponse
type PageOf[T any] struct {
	Items         []T   `json:"items"`
	Page          int   `json:"page"`
	Size          int   `json:"size"`
	TotalElements int64 `json:"totalElements"`
	TotalPages    int   `json:"totalPages"`
}

// Of returns the answer with these items.
func (p Page) Of[T any](items []T, total int64) PageOf[T] {
	return PageOf[T]{items, p.Number, p.Size, total, int((total + int64(p.Size) - 1) / int64(p.Size))}
}

// WritePage sends a part of a list that has total elements.
func WritePage[T any](w http.ResponseWriter, p Page, items []T, total int64) error {
	return WriteJSON(w, p.Of(items, total))
}
