package patient

import (
	"context"
	"testing"
)

func TestNextVisitSerialNumber_RequiresTransaction(t *testing.T) {
	if _, err := (&Conn{}).NextVisitSerialNumber(context.Background(), 1); err == nil {
		t.Fatal("took a serial without a transaction session")
	}
}
