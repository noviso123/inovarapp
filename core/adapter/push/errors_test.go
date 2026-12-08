package push

import (
	"errors"
	"fmt"
	"testing"
)

// O pacote push é só o erro sentinela compartilhado entre FCM/APNs e os
// handlers (notifications, push_dispatch): quando o provedor diz que o
// token não existe mais, o token é removido em vez de retentado.
func TestErrUnregisteredIsStableSentinel(t *testing.T) {
	if ErrUnregistered == nil {
		t.Fatal("ErrUnregistered must not be nil")
	}
	if ErrUnregistered.Error() != "native push token is unregistered" {
		t.Fatalf("ErrUnregistered message=%q", ErrUnregistered.Error())
	}
	// errors.Is precisa reconhecer o sentinela mesmo embrulhado — é assim
	// que notifications.go e push_dispatch.go decidem remover o token.
	wrapped := fmt.Errorf("send failed: %w", ErrUnregistered)
	if !errors.Is(wrapped, ErrUnregistered) {
		t.Error("errors.Is did not match wrapped ErrUnregistered")
	}
	if errors.Is(errors.New("native push token is unregistered"), ErrUnregistered) {
		t.Error("a different error with the same message must not match the sentinel")
	}
}
