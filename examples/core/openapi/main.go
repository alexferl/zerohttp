package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"sync"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/openapi"
)

// User is the API representation of a user.
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// CreateUserRequest is the body accepted by POST /users.
type CreateUserRequest struct {
	Name string `json:"name" validate:"required,min=2,max=50"`
	Age  int    `json:"age" validate:"gte=0,lte=150"`
}

// GetUserRequest binds the path parameter for routes with {id}.
type GetUserRequest struct {
	ID int `path:"id" json:"-" validate:"required,gte=1"`
}

// ListUsersRequest binds the optional query parameter for GET /users.
type ListUsersRequest struct {
	Limit int `query:"limit" json:"-" validate:"omitempty,gte=1,lte=100"`
}

// ListUsersResponse is the body returned by GET /users.
type ListUsersResponse struct {
	Users []User `json:"users"`
}

// UserStore is a small in-memory store.
type UserStore struct {
	mu     sync.RWMutex
	users  map[int]User
	nextID int
}

func NewUserStore() *UserStore {
	return &UserStore{
		users:  make(map[int]User),
		nextID: 1,
	}
}

func (s *UserStore) list(limit int) *ListUsersResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()

	users := make([]User, 0, len(s.users))
	for _, user := range s.users {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })

	if limit > 0 && len(users) > limit {
		users = users[:limit]
	}
	return &ListUsersResponse{Users: users}
}

func (s *UserStore) create(req *CreateUserRequest) *User {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := User{ID: s.nextID, Name: req.Name, Age: req.Age}
	s.users[user.ID] = user
	s.nextID++
	return &user
}

func (s *UserStore) get(id int) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[id]
	if !ok {
		return nil, zh.NewProblemDetail(http.StatusNotFound, "user not found")
	}
	return &user, nil
}

func (s *UserStore) delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.users[id]; !ok {
		return zh.NewProblemDetail(http.StatusNotFound, "user not found")
	}
	delete(s.users, id)
	return nil
}

func main() {
	store := NewUserStore()
	app := zh.New()

	app.GET("/users", openapi.Handler[ListUsersRequest, ListUsersResponse](
		openapi.Endpoint{Summary: "List users", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *ListUsersRequest) (*ListUsersResponse, error) {
			return store.list(req.Limit), nil
		},
	))

	app.POST("/users", openapi.Handler[CreateUserRequest, User](
		openapi.Endpoint{
			Summary: "Create a user",
			Status:  http.StatusCreated,
			Tags:    []string{"users"},
		},
		func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
			return store.create(req), nil
		},
	))

	app.GET("/users/{id}", openapi.Handler[GetUserRequest, User](
		openapi.Endpoint{Summary: "Get a user", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *GetUserRequest) (*User, error) {
			return store.get(req.ID)
		},
	))

	app.DELETE("/users/{id}", openapi.Handler[GetUserRequest, openapi.NoContent](
		openapi.Endpoint{Summary: "Delete a user", Tags: []string{"users"}},
		func(w http.ResponseWriter, r *http.Request, req *GetUserRequest) (*openapi.NoContent, error) {
			if err := store.delete(req.ID); err != nil {
				return nil, err
			}
			return &openapi.NoContent{}, nil
		},
	))

	doc, err := openapi.Collect(app, openapi.Config{
		Info: openapi.Info{
			Title:       "Users API",
			Description: "Example API generated from typed handlers.",
			Version:     "1.0.0",
		},
		Servers: []openapi.Server{{URL: "http://localhost:8080"}},
		Tags:    []openapi.Tag{{Name: "users", Description: "User management"}},
	})
	if err != nil {
		log.Fatal(err)
	}
	app.GET("/openapi.json", doc.Handler())

	log.Fatal(app.Start(context.Background()))
}
