package room_test

import (
	"context"
	"errors"
	"testing"

	"roombooking/internal/domain"
	"roombooking/internal/usecase/room"
)

type fakeRepo struct {
	rooms     []domain.Room
	createErr error
	lastLimit int
}

func (f *fakeRepo) Create(_ context.Context, r *domain.Room) error {
	if f.createErr != nil {
		return f.createErr
	}
	for _, x := range f.rooms {
		if x.Name == r.Name {
			return domain.ErrRoomNameTaken
		}
	}
	r.ID = int64(len(f.rooms) + 1)
	f.rooms = append(f.rooms, *r)
	return nil
}

func (f *fakeRepo) GetByID(_ context.Context, id int64) (domain.Room, error) {
	for _, r := range f.rooms {
		if r.ID == id {
			return r, nil
		}
	}
	return domain.Room{}, domain.ErrRoomNotFound
}

func (f *fakeRepo) List(_ context.Context, afterID int64, limit int) ([]domain.Room, error) {
	f.lastLimit = limit
	var out []domain.Room
	for _, r := range f.rooms {
		if r.ID > afterID && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func TestService_Create(t *testing.T) {
	dbErr := errors.New("db down")
	tests := []struct {
		name    string
		seed    []domain.Room
		repoErr error
		in      room.CreateInput
		wantErr error
	}{
		{"ok", nil, nil, room.CreateInput{Name: "A", Capacity: 5}, nil},
		{"invalid", nil, nil, room.CreateInput{Name: "", Capacity: 5}, domain.ErrInvalidInput},
		{"duplicate", []domain.Room{{ID: 1, Name: "A"}}, nil, room.CreateInput{Name: "A", Capacity: 5}, domain.ErrConflict},
		{"repo error", nil, dbErr, room.CreateInput{Name: "A", Capacity: 5}, dbErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := room.NewService(&fakeRepo{rooms: tt.seed, createErr: tt.repoErr})
			got, err := svc.Create(context.Background(), tt.in)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (got.ID == 0 || got.Name != tt.in.Name) {
				t.Fatalf("unexpected room %+v", got)
			}
		})
	}
}

func TestService_Get(t *testing.T) {
	svc := room.NewService(&fakeRepo{rooms: []domain.Room{{ID: 1, Name: "A", Capacity: 3}}})
	if r, err := svc.Get(context.Background(), 1); err != nil || r.Name != "A" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if _, err := svc.Get(context.Background(), 2); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestService_List(t *testing.T) {
	seed := []domain.Room{{ID: 1, Name: "A"}, {ID: 2, Name: "B"}, {ID: 3, Name: "C"}}
	tests := []struct {
		name       string
		in         room.ListInput
		wantIDs    []int64
		wantNext   int64
		wantFetch  int
		wantErrors bool
	}{
		{"default limit", room.ListInput{}, []int64{1, 2, 3}, 0, room.DefaultLimit + 1, false},
		{"page 1", room.ListInput{Limit: 2}, []int64{1, 2}, 2, 3, false},
		{"page 2", room.ListInput{Limit: 2, After: 2}, []int64{3}, 0, 3, false},
		{"limit too big", room.ListInput{Limit: room.MaxLimit + 1}, nil, 0, 0, true},
		{"negative limit", room.ListInput{Limit: -1}, nil, 0, 0, true},
		{"negative cursor", room.ListInput{After: -1}, nil, 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepo{rooms: seed}
			res, err := room.NewService(repo).List(context.Background(), tt.in)
			if tt.wantErrors {
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Fatalf("err = %v, want invalid input", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Rooms) != len(tt.wantIDs) {
				t.Fatalf("got %d rooms, want %d", len(res.Rooms), len(tt.wantIDs))
			}
			for i, id := range tt.wantIDs {
				if res.Rooms[i].ID != id {
					t.Fatalf("room[%d].ID = %d, want %d", i, res.Rooms[i].ID, id)
				}
			}
			if res.NextAfter != tt.wantNext {
				t.Fatalf("next = %d, want %d", res.NextAfter, tt.wantNext)
			}
			if repo.lastLimit != tt.wantFetch {
				t.Fatalf("fetched limit = %d, want %d", repo.lastLimit, tt.wantFetch)
			}
		})
	}
}
