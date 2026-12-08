package webapp

import (
	"strings"
	"testing"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
)

// A-10: the first appliance is optional and required customer fields are
// validated one by one, with the error next to the field.
func TestValidateTeamCustomerFormRequiresNameAndPhone(t *testing.T) {
	f := &teamCustomerForm{}
	if notice := validateTeamCustomerForm(f); notice == "" {
		t.Fatal("expected a validation notice for an empty form")
	} else if !strings.Contains(notice, "obrigatórios") {
		t.Errorf("unexpected notice %q", notice)
	}
	if f.NameError == "" || f.PhoneError == "" {
		t.Errorf("expected per-field errors, got name=%q phone=%q", f.NameError, f.PhoneError)
	}
	f.Name = "Ana"
	if notice := validateTeamCustomerForm(f); notice == "" || f.NameError != "" || f.PhoneError == "" {
		t.Errorf("expected only the phone error after filling the name: notice=%q name=%q phone=%q", notice, f.NameError, f.PhoneError)
	}
	f.Phone = "27999990000"
	if notice := validateTeamCustomerForm(f); notice != "" {
		t.Errorf("expected no notice for a valid form, got %q", notice)
	}
}

func TestTeamCustomerWantsApplianceOnlyWithRoom(t *testing.T) {
	if teamCustomerWantsAppliance(newTeamCustomerForm()) {
		t.Error("a fresh form (empty room) should not ask for an appliance")
	}
	withRoom := newTeamCustomerForm()
	withRoom.Room = "Sala"
	if !teamCustomerWantsAppliance(withRoom) {
		t.Error("a form with a room should ask for an appliance")
	}
	editing := newTeamCustomerForm()
	editing.Editing, editing.Room = true, "Sala"
	if teamCustomerWantsAppliance(editing) {
		t.Error("editing a customer never creates an appliance")
	}
}

func TestOfflineCustomerPayloadOmitsApplianceWithoutRoom(t *testing.T) {
	customer, appliance := offlineCustomerPayload("cust-1", "app-1", &teamCustomerForm{Name: "Ana", Phone: "27999990000"}, 12000)
	if appliance != nil {
		t.Errorf("expected no appliance payload without a room, got %+v", appliance)
	}
	if _, ok := customer["appliances"]; ok {
		t.Errorf("customer payload should not list appliances without a room: %+v", customer)
	}
	withRoom := &teamCustomerForm{Name: "Ana", Phone: "27999990000", Brand: "LG", Room: "Sala"}
	customer, appliance = offlineCustomerPayload("cust-1", "app-1", withRoom, 12000)
	if appliance == nil || appliance["ambiente"] != "Sala" {
		t.Errorf("expected the appliance payload with a room, got %+v", appliance)
	}
	if _, ok := customer["appliances"]; !ok {
		t.Errorf("customer payload should list the appliance with a room")
	}
}

func TestTeamCustomerFormShowsFieldErrorsAndOptionalAppliance(t *testing.T) {
	f := &teamCustomerForm{NameError: "Informe o nome do cliente.", PhoneError: "Informe o telefone do cliente."}
	p := &serviceCatalogPage{teamCustomerForm: f}
	markup := app.HTMLString(p.teamCustomerCreateForm())
	for _, want := range []string{
		// go-app renders Aria(..., "true") as a bare attribute in HTMLString;
		// in the live DOM setAttribute writes aria-invalid="true".
		`aria-invalid`,
		`aria-describedby="team-customer-name-error"`,
		`id="team-customer-name-error"`,
		"Informe o nome do cliente.",
		`aria-describedby="team-customer-phone-error"`,
		"Informe o telefone do cliente.",
		"Primeiro aparelho (opcional)",
		"Ambiente / Cômodo (opcional)",
		"Sem ambiente, só o cliente é cadastrado",
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("customer form missing %q", want)
		}
	}
	if strings.Contains(markup, "Ambiente / Cômodo *") {
		t.Errorf("room field should no longer be marked required")
	}
}
