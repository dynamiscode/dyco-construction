package finance

import (
	"github.com/dynamiscode/dyco-construction/internal/appmodules/base"
	appfinance "github.com/dynamiscode/dyco-construction/internal/finance"
)

func Compose(shared *base.Services) *appfinance.Service {
	return appfinance.NewService(shared.DB, shared.Identity)
}
