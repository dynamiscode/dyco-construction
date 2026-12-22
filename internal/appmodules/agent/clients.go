package agent

import (
	"fmt"

	"github.com/dynamiscode/dyco-construction/internal/clients"
	"github.com/dynamiscode/dyco-construction/internal/mcpserver"
)

func ComposeClients(services *Services, clientService *clients.Service) error {
	if services == nil {
		return fmt.Errorf("compose Agent clients: nil services")
	}
	services.options = append(services.options, mcpserver.WithClients(clientService))
	return nil
}
