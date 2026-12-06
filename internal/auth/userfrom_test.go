package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/robpatriot/nommie/internal/auth"
	"github.com/robpatriot/nommie/internal/storage"
)

func TestUserFromWithoutTheMiddleware(t *testing.T) {
	user, err := auth.UserFrom(context.Background())
	if err == nil {
		t.Fatal("UserFrom succeeded for a request that did not pass the middleware")
	}
	if errors.Is(err, auth.ErrSignedOut) {
		t.Error("a request that did not pass the middleware is answered as signed out")
	}
	if user != (storage.User{}) {
		t.Errorf("user %+v came with the error", user)
	}
}
