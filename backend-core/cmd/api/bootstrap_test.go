package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/przem4l/remedylog/internal/database"
	"github.com/przem4l/remedylog/internal/database/dbmock"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/bcrypt"
)

const (
	bootstrapEmail = "admin@example.com"
	bootstrapPass  = "Bootstrap1!"
)

func TestBootstrapAdmin(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()

	t.Run("empty db creates one admin", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		db.EXPECT().CountUsers(gomock.Any()).Return(int64(0), nil)
		db.EXPECT().CreateUser(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, arg database.CreateUserParams) (database.User, error) {
				if arg.Email != bootstrapEmail {
					t.Errorf("email = %q", arg.Email)
				}
				if arg.Role != "admin" {
					t.Errorf("role = %q", arg.Role)
				}
				if err := bcrypt.CompareHashAndPassword([]byte(arg.HashedPassword), []byte(bootstrapPass)); err != nil {
					t.Errorf("hash does not match password: %v", err)
				}
				return database.User{ID: uuid.New(), Email: arg.Email, Role: arg.Role}, nil
			},
		).Times(1)

		if err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, bootstrapPass, logger); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	})

	t.Run("second start does not create again", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		db.EXPECT().CountUsers(gomock.Any()).Return(int64(1), nil)

		if err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, bootstrapPass, logger); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	})

	t.Run("existing users are not overwritten", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		db.EXPECT().CountUsers(gomock.Any()).Return(int64(5), nil)

		if err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, bootstrapPass, logger); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	})

	t.Run("weak password fails without creating", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		db.EXPECT().CountUsers(gomock.Any()).Return(int64(0), nil)

		err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, "short", logger)
		if err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("env unset is a no-op", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)

		if err := bootstrapAdmin(ctx, passthroughTx(db), "", "", logger); err != nil {
			t.Fatalf("bootstrap: %v", err)
		}
	})

	t.Run("only one env set fails without creating", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)

		if err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, "", logger); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("count error does not create", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		db := dbmock.NewMockQuerier(ctrl)
		db.EXPECT().CountUsers(gomock.Any()).Return(int64(0), errors.New("db down"))

		if err := bootstrapAdmin(ctx, passthroughTx(db), bootstrapEmail, bootstrapPass, logger); err == nil {
			t.Fatal("expected error")
		}
	})
}
