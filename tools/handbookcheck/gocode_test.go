package main

import (
	"reflect"
	"sort"
	"testing"
)

const ticketSrc = `package ticket

type Status string

const StatusNew Status = "new"

var DefaultLimit = 10

type Service struct{}

func (s *Service) Close(id int) error { return nil }

func (s Pair[T]) Get() {}

func helper() {}
`

func TestGoSymbols(t *testing.T) {
	syms, err := goSymbols("ticket.go", []byte(ticketSrc))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for s := range syms {
		got = append(got, s)
	}
	sort.Strings(got)
	want := []string{"DefaultLimit", "Pair.Get", "Service", "Service.Close", "Status", "StatusNew", "helper"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestGoSymbolsMembers(t *testing.T) {
	src := `package store

type Store interface {
	Get(id int) error
	Put(id int)
}

type Ticket struct {
	Subject string
	A, B    int
	Embedded
}
`
	syms, err := goSymbols("store.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Store.Get", "Store.Put", "Ticket.Subject", "Ticket.A", "Ticket.B"} {
		if !syms[name] {
			t.Errorf("%s not declared; got %v", name, syms)
		}
	}
	if syms["Ticket.Embedded"] {
		t.Errorf("embedded fields have no name and must not be symbols")
	}
}

func TestGoSymbolsParseError(t *testing.T) {
	if _, err := goSymbols("bad.go", []byte("package x\nfunc (")); err == nil {
		t.Fatal("want parse error")
	}
}

func TestEnvVars(t *testing.T) {
	src := `package config

import "os"

const envDatabaseURL = "NOT_READ_HERE"

type Config struct {
	DatabaseURL string ` + "`envconfig:\"DATABASE_URL\" required:\"true\"`" + `
	HTTPPort    int    ` + "`envconfig:\"HTTP_PORT\" default:\"8080\"`" + `
	Unrelated   string ` + "`json:\"unrelated\"`" + `
}

func lookup() {
	_, _ = os.LookupEnv("SESSION_SECRET")
	_ = os.Getenv("JWT_SECRET")
	_ = os.Getenv(envDatabaseURL)
}
`
	refs, err := envVars("config.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range refs {
		got = append(got, r.Name)
	}
	want := []string{"DATABASE_URL", "HTTP_PORT", "SESSION_SECRET", "JWT_SECRET"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	if refs[0].Line != 8 {
		t.Errorf("DATABASE_URL line %d want 8", refs[0].Line)
	}
}

func TestTSHasSymbol(t *testing.T) {
	src := "export function applyTheme(name: string) {}\nconst themeKey = 1;\nexport default class Panel {}\ninterface Props {}\n" +
		"// function commented(): not a declaration\nconst label = \"enum Words\";\n  document.body.dataset.theme = name;"
	cases := map[string]bool{
		"applyTheme": true,
		"themeKey":   true,
		"Panel":      true,
		"Props":      true,
		"apply":      false,
		"missing":    false,
		"document":   false, // used in a body in the real fixture, never declared
		"commented":  false, // only in a comment
		"Words":      false, // only in a string
	}
	for name, want := range cases {
		if got := tsHasSymbol(src, name); got != want {
			t.Errorf("tsHasSymbol(%q) = %v want %v", name, got, want)
		}
	}
}
