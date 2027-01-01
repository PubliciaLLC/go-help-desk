package user

import (
	"context"
	"testing"
	"time"
)

func TestImportClassify(t *testing.T) {
	gone := time.Now()
	cases := []struct {
		name   string
		holder *User
		want   Holder
	}{
		{"nobody", nil, HolderNone},
		{"a live account", &User{}, HolderLive},
		{"a disabled account", &User{Disabled: true}, HolderLive},
		{"a service account", &User{ServiceAccount: true}, HolderLive},
		{"a deleted account", &User{DeletedAt: &gone}, HolderDeleted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{store: &impStore{holder: tc.holder}}
			got, err := s.ImportClassify(context.Background(), "a@x.test")
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
