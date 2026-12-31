package repository

import (
	"context"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

// UserRepository abstracts user persistence so the service layer
// does not depend on a concrete database.
//
// Implementations must return model.ErrNotFound for missing rows and
// *model.ConflictError for unique constraint violations.
type UserRepository interface {
	Create(ctx context.Context, in model.CreateUserInput) (*model.User, error)
	GetByID(ctx context.Context, id string) (*model.User, error)
	GetByEmail(ctx context.Context, email string) (*model.User, error)
	GetByUsername(ctx context.Context, username string) (*model.User, error)
	List(ctx context.Context, limit, offset int) ([]model.User, error)
	Update(ctx context.Context, id string, in model.UpdateUserInput) (*model.User, error)
	Delete(ctx context.Context, id string) error
}
