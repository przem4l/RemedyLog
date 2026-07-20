package main

import (
	"encoding/json"
	"net/http"

	"github.com/przem4l/remedylog/internal/database"
	"golang.org/x/crypto/bcrypt"
)

func (cfg *apiConfig) handlerUsersCreate(w http.ResponseWriter, r *http.Request, user database.User) {
	type parameters struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	if err := decoder.Decode(&params); err != nil {
		respondWithError(w, http.StatusBadRequest, "Couldn't decode parameters", err)
		return
	}

	if params.Role == "" {
		respondWithError(w, http.StatusBadRequest, "Role is required", nil)
		return
	}

	if getRoleLevel(params.Role) == 0 {
		respondWithError(w, http.StatusBadRequest, "Invalid role provided", nil)
		return
	}

	if len(params.Password) < 8 {
		respondWithError(w, http.StatusBadRequest, "Password must be at least 8 characters long", nil)
		return
	}

	var hasUpper, hasNumber, hasSpecial bool
	for _, char := range params.Password {
		switch {
		case char >= 'A' && char <= 'Z':
			hasUpper = true
		case char >= '0' && char <= '9':
			hasNumber = true
		case char >= '!' && char <= '/' || char >= ':' && char <= '@' || char >= '[' && char <= '`' || char >= '{' && char <= '~':
			hasSpecial = true
		}
	}

	if !hasUpper || !hasNumber || !hasSpecial {
		respondWithError(w, http.StatusBadRequest, "Password must contain at least one uppercase letter, one number, and one special character", nil)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(params.Password), bcrypt.DefaultCost)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't hash password", err)
		return
	}

	newUser, err := cfg.DB.CreateUser(r.Context(), database.CreateUserParams{
		Email:          params.Email,
		HashedPassword: string(hashedPassword),
		Role:           params.Role,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "Couldn't create user", err)
		return
	}

	respondWithJSON(w, http.StatusCreated, databaseUserToUser(newUser))
}

func (cfg *apiConfig) handlerUsersGet(w http.ResponseWriter, r *http.Request, user database.User) {
	respondWithJSON(w, http.StatusOK, databaseUserToUser(user))
}
