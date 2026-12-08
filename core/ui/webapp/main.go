package webapp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/maxence-charriere/go-app/v11/pkg/app"
	"inovarapp/core/adapter/alertcron"
	"inovarapp/core/adapter/cep"
	mailadapter "inovarapp/core/adapter/email"
	"inovarapp/core/adapter/googlecalendar"
	"inovarapp/core/adapter/googlecontacts"
	"inovarapp/core/adapter/httpapi"
	"inovarapp/core/adapter/supabase"
	"inovarapp/core/adapter/webpush"
	"inovarapp/core/adapter/whatsapp"
	"inovarapp/core/adapter/whatsappqueue"
	"inovarapp/core/domain"
)

type serviceCatalogPage struct {
	app.Compo

	email                             string
	password                          string
	confirmation                      string
	passwordVisible                   bool
	confirmationVisible               bool
	portalPasswordVisible             bool
	portalPasswordConfirmVisible      bool
	portalData                        *domain.CustomerPortalData
	portalLoading                     bool
	portalError                       string
	portalLoadedFor                   string
	portalBusinessWhats               string
	portalBusinessWhatsLoaded         string
	portalBusinessWhatsLoading        bool
	portalServiceStatuses             map[string]string
	offlineMode                       bool
	teamServices                      []map[string]any
	teamAppointments                  []map[string]any
	teamCustomers                     []map[string]any
	teamBudgets                       []domain.BudgetEstimate
	teamBudgetOpenID                  string
	teamBudgetForm                    *teamBudgetForm
	teamBudgetPrompt                  *teamBudgetPrompt
	teamBudgetSearch                  string
	teamBudgetFilter                  string
	teamBudgetMonth                   string
	teamFinanceMonth                  string
	teamFinanceAll                    bool
	teamFinanceMessage                string
	teamFinanceCopied                 bool
	notificationCenterOpen            bool
	notificationFilter                string
	notifications                     []localNotification
	notificationToastTitle            string
	notificationToastText             string
	teamBudgetMessage                 string
	teamBudgetWhatsAppURL             string
	teamBudgetBusy                    bool
	teamBudgetConfirm                 string
	teamBudgetScheduleID              string
	teamBudgetScheduleDate            string
	teamBudgetScheduleTime            string
	teamBudgetScheduleMessage         string
	teamReturnHistory                 []map[string]any
	teamDashboard                     teamDashboardSummary
	teamActiveSection                 string
	teamWhatsAppQueue                 []whatsAppQueueItem
	teamWhatsAppQueueCounts           map[string]int
	teamWhatsAppQueueLoading          bool
	teamWhatsAppQueueError            string
	teamWhatsAppQueueLoaded           bool
	teamWhatsAppQueueUpdatedAt        string
	teamWhatsAppQueueRefreshScheduled bool
	teamQRCodePhone                   string
	teamQRCodeMessage                 string
	teamQRCodePayload                 string
	teamQRCodePNG                     string
	teamQRCodeDownload                string
	teamQRCodeSVG                     string
	teamQRCodeError                   string
	teamNavOpen                       bool
	// teamFocusSectionOnMount moves keyboard focus to the new section
	// heading after a navigation (A-01). Set by selectTeamSection and
	// consumed (cleared) by teamSectionHeading.OnMount.
	teamFocusSectionOnMount     bool
	teamQueueSection            string
	teamQueueFilter             string
	teamQueueSearch             string
	teamQueueSelectedKey        string
	teamRequestFilter           string
	teamRequestSearch           string
	teamCustomerSearch          string
	teamCustomerExpandedID      string
	teamCustomerForm            *teamCustomerForm
	teamCustomerReturnToBudget  bool
	teamCustomerTemporaryAccess *teamCustomerTemporaryAccess
	teamCustomerAccessCopied    bool
	teamCustomerAccessNotice    string
	teamApplianceForm           *teamApplianceForm
	teamPhotoApplianceID        string
	teamAppliancePhotos         []appliancePhoto
	teamPhotoNotice             string
	teamPhotoBusy               bool
	teamHistoryApplianceID      string
	teamHistoryForm             *teamHistoryForm
	teamHistoryRows             []map[string]any
	teamHistoryLegacyRows       []map[string]any
	teamHistoryNotice           string
	teamServiceDetail           map[string]any
	teamServiceReceiptEdit      bool
	teamServiceDeleteNotice     string
	teamServicePhotoID          string
	teamServicePhotos           []appliancePhoto
	teamServicePhotoBusy        bool
	teamServicePhotoNotice      string
	teamServiceWhatsAppURL      string
	teamPDFBusy                 bool
	teamPDFNotice               string
	teamServiceEdit             *teamServiceEditForm
	teamCalendarConnected       bool
	teamCalendarLastSync        string
	teamCalendarBusy            bool
	teamCalendarNotice          string
	authLifecycleStop           func()
	notificationLifecycleStop   func()
	teamAgendaMonth             string
	teamAgendaView              string
	teamAgendaStatus            string
	teamAgendaWeek              string
	pushBusy                    bool
	pushChecking                bool
	pushEnabled                 bool
	pushNotice                  string
	localNotificationsEnabled   bool
	locationBusy                bool
	locationCoordinates         string
	locationAccuracy            string
	locationNotice              string
	teamCustomerNotice          string
	teamCustomerConfirm         string
	teamCustomerActionSaving    bool
	teamBackupPending           string
	teamBackupRestoreBusy       bool
	teamLoading                 bool
	teamMutationRetryScheduled  bool
	teamError                   string
	teamLoadedFor               string
	teamScheduleServiceID       string
	teamScheduleDate            string
	teamScheduleTime            string
	teamCallScheduleServiceID   string
	teamCallScheduleDate        string
	teamCallScheduleTime        string
	teamCallScheduleNotes       string
	teamCallScheduleMessage     string
	teamScheduleSaving          bool
	teamNewAppointment          *teamAppointmentForm
	teamNewAppointmentSaving    bool
	teamNewAppointmentNotice    string
	teamDirectServiceForm       *teamDirectServiceForm
	teamDirectServiceSaving     bool
	teamStartServiceForm        *teamStartServiceForm
	teamStartServiceSaving      bool
	teamCancelServiceID         string
	teamCancelSaving            bool
	teamActionMessage           string
	teamProfile                 domain.TechnicianProfile
	teamCatalogForm             *teamCatalogForm
	teamCatalogSaving           bool
	teamCatalogNotice           string
	teamCatalogConfirmKey       string
	teamSettingsOpen            bool
	teamSettingsForm            *teamSettingsForm
	teamSettingsSaving          bool
	teamSettingsNotice          string
	teamEmailGoogleConnected    bool
	teamEmailGoogleReady        bool
	teamEmailGoogleAccount      string
	teamEmailBusy               bool
	teamEmailNotice             string
	teamWhatsAppStatus          map[string]any
	teamWhatsAppQR              string
	teamWhatsAppPairing         string
	teamWhatsAppPhone           string
	teamWhatsAppBusy            bool
	teamWhatsAppNotice          string
	teamWhatsAppConfirm         string
	teamWhatsAppMetaExpanded    bool
	teamWhatsAppGeneration      uint64
	teamWhatsAppSaved           bool
	teamInboxMessages           []map[string]any
	teamInboxBusy               bool
	teamInboxLoaded             bool
	teamInboxNotice             string
	teamInboxReplyID            string
	teamInboxReplyText          string
	teamInboxReplyBusy          bool
	teamCalendarFeedTokens      []map[string]any
	teamCalendarFeedBusy        bool
	teamCalendarFeedLoaded      bool
	teamCalendarFeedNotice      string
	teamMessageKey              string
	teamMessageDraft            string
	teamMessageInterval         string
	teamMessageSaving           bool
	teamMessageNotice           string
	teamCompletion              *teamCompletionForm
	teamReceiptURL              string
	portalRequestType           string
	portalRequestProblem        string
	portalRequestNotes          string
	portalRequestDate           string
	portalRequestAppliance      string
	portalRequestBusy           bool
	portalRequestFeedback       string
	portalRequestOpen           bool
	portalProfilePhotoURL       string
	teamProfilePhotoURL         string
	teamProfilePhotoLoaded      string
	teamProfilePhotoBusy        bool
	teamProfilePhotoError       string
	teamProfilePhotoConfirm     bool
	portalProfilePhotoBusy      bool
	portalProfilePhotoError     string
	portalProfilePhotoNotice    string
	portalProfilePhotoLoaded    string
	portalProfilePhotoConfirm   bool
	portalProfileOpen           bool
	portalProfileForm           customerProfileForm
	portalProfileBusy           bool
	portalProfileNotice         string
	portalProfileSaved          bool
	portalProfileCEPLooking     bool
	portalProfileCEPGeneration  uint64
	portalProfileCEPMessage     string
	portalProfileCEPSuggestion  *cep.Address
	portalPasswordOpen          bool
	portalPassword              string
	portalPasswordConfirm       string
	portalPasswordBusy          bool
	portalPasswordError         string
	portalPasswordNotice        string
	portalApplianceOpen         bool
	portalApplianceBrand        string
	portalApplianceModel        string
	portalApplianceBTUs         string
	portalApplianceType         string
	portalApplianceRoom         string
	portalApplianceBusy         bool
	portalApplianceFeedback     string
	portalApplianceSaved        bool
	budgetToSign                map[string]any
	budgetSignature             string
	budgetBusy                  bool
	budgetFeedback              string
	portalPDFBusy               bool
	portalPDFNotice             string
	budgetDecline               map[string]any
	fullName                    string
	whatsapp                    string
	address                     string
	neighborhood                string
	city                        string
	postalCode                  string
	signupPostalLoading         bool
	signupPostalGeneration      uint64
	signupPostalMessage         string
	signupPostalSuggestion      *cep.Address
	authMode                    string
	authOpen                    bool
	recoveryOpen                bool
	recoveryRequired            bool
	recoveryDone                bool
	authBusy                    bool
	refreshingSession           bool
	authError                   string
	authSuccess                 string
	authNotice                  string
	session                     *supabase.AuthSession
	caller                      *supabase.Caller
}

func (p *serviceCatalogPage) Render() app.UI {
	isTeam := p.caller != nil && (p.caller.Role == domain.RoleTechnician || p.caller.Role == domain.RoleAdmin)
	headerClass := "topbar"
	rootClass := "inovar-app"
	if p.caller == nil {
		headerClass += " topbar--guest"
		rootClass += " inovar-app--guest"
	}
	if isTeam {
		headerClass += " topbar--team"
		rootClass += " inovar-app--team"
	}
	headerItems := []app.UI{}
	brand := app.Div().Class("brand").Body(
		app.Img().Src("/web/icon-192.png").Alt(brandName).Class("brand__mark"),
		app.Div().Body(
			app.P().Class("brand__name").Body(app.Text(brandWordmark)),
			app.P().Class("brand__subtitle").Body(app.Text("REFRIGERAÇÃO & CLIMATIZAÇÃO")),
		),
	)
	if p.caller == nil {
		headerItems = append(headerItems, brand)
	} else {
		headerItems = append(headerItems, brand, app.Div().Class("topbar__actions").Body(p.notificationCenter(), p.accountControl()))
	}
	if isTeam {
		headerItems = append(headerItems, p.teamWorkspaceNavigation())
	}
	header := app.Header().Class(headerClass).Body(headerItems...)

	workspace := make([]app.UI, 0, 3)
	localQRCode := isTeam && p.teamActiveSection == "qr-code"
	if p.offlineMode && !localQRCode {
		workspace = append(workspace, app.Div().Class("auth-notice").Attr("role", "status").Body(
			app.P().Body(app.Text("Não foi possível confirmar a conexão com o sistema. Mostrando os últimos dados salvos desta conta. Alterações compatíveis ficam pendentes até a sessão ser validada; novos cadastros, anexos e integrações precisam de conexão.")),
			app.Button().Class("auth-link").Type("button").OnClick(func(ctx app.Context, event app.Event) {
				event.PreventDefault()
				p.restoreSession(ctx)
				ctx.Update()
			}).Body(app.Text("Tentar reconectar")),
		))
	}
	if p.authNotice != "" && !(localQRCode && p.offlineMode) {
		workspace = append(workspace, app.Div().Class("auth-notice").Body(app.Text(p.authNotice)))
	}
	if !isTeam {
		if p.caller == nil {
			workspace = append(workspace, app.Section().Class("guest-welcome").Body(
				app.Div().Class("guest-welcome__brand").Body(
					app.Img().Src("/web/icon-192.png").Alt(brandName).Class("guest-welcome__mark"),
					app.Div().Body(app.Strong().Body(app.Text("INOVAR")), app.Span().Body(app.Text("REFRIGERAÇÃO"))),
				),
				app.H1().Class("guest-welcome__title").Body(app.Text("Bem-vindo ao InovarApp")),
				app.P().Class("guest-welcome__description").Body(app.Text("Acompanhe seus aparelhos, solicite atendimentos e consulte garantias. Clientes e técnicos entram com o mesmo login usado no site da Inovar.")),
				app.Button().Class("guest-welcome__primary").Type("button").OnClick(p.openAuth).Body(app.Span().Body(app.Text("↪")), app.Text("Entrar no App")),
				app.Button().Class("guest-welcome__secondary").Type("button").OnClick(p.openSignup).Body(app.Text("Sou Cliente • Criar Minha Conta")),
				app.Div().Class("guest-welcome__features").Body(
					app.Div().Body(app.Span().Class("guest-welcome__feature-icon guest-welcome__feature-icon--safe").Body(app.Text("♢")), app.Span().Body(app.Text("Dados protegidos"))),
					app.Div().Body(app.Span().Class("guest-welcome__feature-icon guest-welcome__feature-icon--service").Body(app.Text("≋")), app.Span().Body(app.Text("Todos os serviços"))),
					app.Div().Body(app.Span().Class("guest-welcome__feature-icon guest-welcome__feature-icon--sync").Body(app.Text("▯")), app.Span().Body(app.Text("Site + App sincronizados"))),
				),
			))
		}
	}
	if p.caller != nil && p.caller.Role == domain.RoleCustomer {
		workspace = append(workspace, p.customerPortalSection())
	}
	if p.caller != nil && (p.caller.Role == domain.RoleTechnician || p.caller.Role == domain.RoleAdmin) {
		workspace = append(workspace, p.teamOperationsSection())
	}
	body := []app.UI{app.A().Class("skip-link").Href("#main-content").Body(app.Text("Pular para o conteúdo")), header, app.Main().ID("main-content").Class("workspace").Body(workspace...)}
	if p.teamCustomerForm != nil {
		body = append(body, p.teamCustomerDialog())
	}
	if p.teamApplianceForm != nil {
		body = append(body, p.teamApplianceDialog())
	}
	if p.teamCustomerConfirm != "" {
		body = append(body, teamCustomerActionDialog(p, p.teamCustomerConfirm))
	}
	if p.teamBackupPending != "" {
		body = append(body, p.teamBackupRestoreDialog())
	}
	if p.teamCustomerTemporaryAccess != nil {
		body = append(body, p.teamCustomerTemporaryAccessDialog())
	}
	if p.teamScheduleServiceID != "" {
		body = append(body, p.teamScheduleDialog())
	}
	if p.teamCancelServiceID != "" {
		body = append(body, p.teamCancellationDialog())
	}
	if p.notificationToastTitle != "" {
		body = append(body, p.notificationToast())
	} else if p.teamActionMessage != "" {
		body = append(body, p.teamActionToast())
	}
	if p.recoveryOpen {
		body = append(body, p.passwordRecoveryModal())
	}
	if p.authOpen {
		body = append(body, p.authModal())
	}
	if p.teamHistoryForm != nil {
		body = append(body, p.teamHistoryDialog())
	}
	if p.teamServiceDetail != nil {
		body = append(body, p.teamServiceDetailDialog())
	}
	if p.teamSettingsOpen {
		body = append(body, p.teamSettingsDialog())
	}
	if p.teamBudgetConfirm != "" {
		body = append(body, p.teamBudgetConfirmDialog())
	}
	if p.teamBudgetPrompt != nil {
		body = append(body, p.teamBudgetPromptDialog())
	}
	if p.teamProfilePhotoConfirm {
		body = append(body, p.teamProfilePhotoRemovalDialog())
	}
	return app.Div().Class(rootClass).Body(body...)
}

func registerServerHandlers() http.Handler {
	registerAppRoutes()
	mux := http.NewServeMux()
	registerAPIHandlers(mux)
	mux.HandleFunc("/downloads", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/downloads/", http.StatusTemporaryRedirect)
	})
	mux.Handle("/downloads/", downloadsFilesHandler())
	mux.Handle("/", newAppHandler())
	return requestIDMiddleware(mobileCORSMiddleware(rateLimitAPIMiddleware(mux, apiRateLimiter)))
}

// NewAPIHandler builds the Go HTTP API without the HTML/WASM shell, allowing
// serverless hosts to expose the same handlers independently of the UI.
//
// Cold start (O-02, investigado 2026-12-08): a alavanca em código é a região
// gru1 (O-05, vercel.json); TTFB e cold start NÃO são mensuráveis a partir
// do repo — medir no painel da Vercel (projeto inovarapp → Observability →
// função api/go: duração de init e contagem de cold starts). O cron diário
// da Vercel (12:00 UTC, /api/cron/alertas) atinge a mesma função uma vez
// por dia e a aquece incidentalmente — não é um warmer por desenho.
// Custo por invocação conhecido e NÃO corrigido aqui: api/go.go constrói um
// handler novo a cada request (mux + cliente Supabase). Não há cache do
// handler porque o env é lido na construção e os testes dependem de
// handlers novos por env (api_health_test.go usa t.Setenv + NewAPIHandler);
// cachear exigiria invalidação por snapshot de env.
func NewAPIHandler() http.Handler {
	mux := http.NewServeMux()
	registerAPIHandlers(mux)
	return requestIDMiddleware(mobileCORSMiddleware(rateLimitAPIMiddleware(mux, apiRateLimiter)))
}

func registerAPIHandlers(mux *http.ServeMux) {
	// Endpoints de observabilidade: não tocam no Supabase nem em nenhum
	// serviço externo, então respondem mesmo com o banco fora do ar. A
	// versão é a mesma do shell PWA (hash do bundle + APP_VERSION); o
	// commit vem de VERCEL_GIT_COMMIT_SHA quando disponível e nunca é
	// inventado — sem ele, o campo é omitido.
	appVersion := frontendAssetVersion(webRoot(), configuredValue("APP_VERSION"))
	appCommit := configuredValue("VERCEL_GIT_COMMIT_SHA")
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
			return
		}
		android, ios := nativePushStatus()
		web := "disabled"
		if configuredValue("VAPID_PUBLIC_KEY") != "" && configuredValue("VAPID_PRIVATE_KEY") != "" {
			web = "configured"
		}
		// Sondas de banco e WhatsApp em paralelo (O-27): cada uma tem
		// timeout de 2 s e o health nunca trava por integração fora do ar.
		type probeResult struct {
			name  string
			state string
		}
		probeChannel := make(chan probeResult, 2)
		go func() { probeChannel <- probeResult{"database", healthDatabaseStatus()} }()
		go func() { probeChannel <- probeResult{"whatsapp", healthWhatsAppStatus()} }()
		health := apiHealthResponse{
			Status: "ok",
			Push:   apiPushStatus{Android: android, IOS: ios, Web: web},
			Cron:   healthCronStatus(),
		}
		for i := 0; i < 2; i++ {
			probe := <-probeChannel
			if probe.name == "database" {
				health.Database = probe.state
			} else {
				health.WhatsApp = probe.state
			}
		}
		writeAPIJSON(w, http.StatusOK, health)
	})
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Método não permitido"})
			return
		}
		writeAPIJSON(w, http.StatusOK, apiVersionResponse{Version: appVersion, Commit: appCommit})
	})

	accountsClient, _ := serverSupabaseClient()
	webPushSender := webpush.Sender{PublicKey: configuredValue("VAPID_PUBLIC_KEY"), PrivateKey: configuredValue("VAPID_PRIVATE_KEY"), Subject: configuredValue("VAPID_SUBJECT")}
	androidPushSender, iosPushSender := configuredNativePushSenders()
	teamPushNotifier := httpapi.TeamPushNotifier{Supabase: accountsClient, WebSender: webPushSender, AndroidSender: androidPushSender, IOSSender: iosPushSender}
	mux.Handle("/api/google-contacts", googlecontacts.Handler{Supabase: accountsClient})
	mux.Handle("/api/google-calendar", googlecalendar.Handler{
		Supabase:     accountsClient,
		ClientID:     configuredValue("GOOGLE_CLIENT_ID"),
		ClientSecret: configuredValue("GOOGLE_CLIENT_SECRET"),
	})
	mux.Handle("/api/google-email", httpapi.GoogleEmailHandler{
		Supabase:     accountsClient,
		ClientID:     configuredValue("GOOGLE_CLIENT_ID"),
		ClientSecret: configuredValue("GOOGLE_CLIENT_SECRET"),
	})
	mux.Handle("/api/contas", httpapi.AccountsHandler{
		Supabase:         accountsClient,
		WhatsApp:         whatsapp.Sender{},
		WhatsAppDefaults: serverWhatsAppConfig(),
	})
	mux.Handle("/api/orcamento-resposta", httpapi.BudgetResponseHandler{
		Supabase:         accountsClient,
		Notifier:         teamPushNotifier,
		WhatsApp:         whatsapp.Sender{},
		WhatsAppDefaults: serverWhatsAppConfig(),
	})
	mux.Handle("/api/configuracoes", httpapi.SettingsHandler{
		Supabase:    accountsClient,
		EmailAPIKey: configuredValue("EMAIL_API_KEY"),
		EmailFrom:   configuredValue("EMAIL_FROM"),
	})
	mux.Handle("/api/backup", httpapi.BackupHandler{Supabase: accountsClient})
	// O-18: fallback Gmail SMTP (EMAIL_GMAIL_USER/EMAIL_GMAIL_PASS, senha
	// de app legada) MANTIDO de propósito — o dono ainda não conectou o
	// OAuth do Google (P1-4) e o SMTP é hoje o único canal de e-mail
	// garantido em produção. NÃO remover antes de: (1) o OAuth ser
	// conectado nas Configurações e o refresh token estar armazenado;
	// (2) um envio real via OAuth (ou Resend) ser confirmado em produção;
	// (3) remover as duas leituras aqui (linhas abaixo e EmailDefaults
	// do cronHandler) e em cmd/cron/main.go, e o caminho SMTP em
	// core/adapter/email. Ver também o teste
	// TestEmailHandlerUsesLegacyAppPasswordOnlyBeforeGoogleMigration.
	mux.Handle("/api/email", httpapi.EmailHandler{Supabase: accountsClient, Sender: mailadapter.ConfiguredSender{}, Defaults: mailadapter.Config{
		Username: configuredValue("EMAIL_GMAIL_USER"), Password: configuredValue("EMAIL_GMAIL_PASS"),
		GoogleClientID: configuredValue("GOOGLE_CLIENT_ID"), GoogleClientSecret: configuredValue("GOOGLE_CLIENT_SECRET"),
	}})
	// Serverless sender (Fase 3, W-01): quando WHATSAPP_DB_DSN existe, o
	// envio sai direto da Vercel via whatsmeow, sem o Render. A mesma
	// instância atende o dreno da fila e o status/saúde da sessão, para
	// que o estado da conexão e o intervalo mínimo entre conexões sejam
	// compartilhados. Sem a DSN, segue o transporte HTTP legado (Render).
	directSender := directWhatsAppSender()
	queueSender := whatsapp.MessageSender(whatsapp.Sender{})
	if directSender != nil {
		queueSender = directSender
	}
	cronHandler := alertcron.Handler{
		Supabase: accountsClient, Secret: configuredValue("CRON_SECRET"),
		Months: configuredInt("ALERTA_MESES", 3), MaxLateDays: configuredInt("ALERTA_MAX_ATRASO_DIAS", 180),
		WhatsAppDefaults: serverWhatsAppConfig(),
		QueueSender:      queueSender,
		EmailDefaults:    mailadapter.Config{APIKey: configuredValue("EMAIL_API_KEY"), From: configuredValue("EMAIL_FROM"), Username: configuredValue("EMAIL_GMAIL_USER"), Password: configuredValue("EMAIL_GMAIL_PASS"), GoogleClientID: configuredValue("GOOGLE_CLIENT_ID"), GoogleClientSecret: configuredValue("GOOGLE_CLIENT_SECRET")},
		PushDefaults:     webpush.Sender{PublicKey: configuredValue("VAPID_PUBLIC_KEY"), PrivateKey: configuredValue("VAPID_PRIVATE_KEY"), Subject: configuredValue("VAPID_SUBJECT")},
	}
	mux.Handle("/api/cron/alertas", cronHandler)
	mux.Handle("/api/cron/agenda-uma-hora", cronHandler)
	mux.Handle("/api/cron/whatsapp-fila", cronHandler)
	mux.Handle("/api/portal/cliente", httpapi.CustomerPortalHandler{Supabase: accountsClient})
	mux.Handle("/api/cliente/perfil", httpapi.CustomerProfileHandler{Supabase: accountsClient})
	mux.Handle("/api/cliente/aparelhos", httpapi.CustomerAppliancesHandler{Supabase: accountsClient})
	mux.Handle("/api/servicos", httpapi.ServicesHandler{Supabase: accountsClient, ScheduleMaintenance: cronHandler.SyncMaintenance})
	mux.Handle("/api/clientes", httpapi.CustomersHandler{Supabase: accountsClient})
	mux.Handle("/api/orcamentos", httpapi.TeamBudgetsHandler{Supabase: accountsClient})
	mux.Handle("/api/orcamento-equipe", httpapi.TeamBudgetMutationHandler{Supabase: accountsClient})
	mux.Handle("/api/aparelhos", httpapi.TeamAppliancesHandler{Supabase: accountsClient})
	mux.Handle("/api/cliente/servicos", httpapi.CustomerServicesHandler{Supabase: accountsClient, Notifier: teamPushNotifier})
	mux.Handle("/api/agendamentos", httpapi.AppointmentsHandler{Supabase: accountsClient, ScheduleMaintenance: cronHandler.SyncMaintenance})
	mux.Handle("/api/historico", httpapi.ServiceHistoryHandler{Supabase: accountsClient, ScheduleMaintenance: cronHandler.SyncMaintenance})
	mux.Handle("/api/aparelho-manutencao", httpapi.ApplianceMaintenanceHandler{Supabase: accountsClient, ScheduleMaintenance: cronHandler.SyncMaintenance})
	mux.Handle("/api/os-pdf", httpapi.ServiceOrderPDFHandler{
		Supabase: accountsClient, WhatsApp: whatsapp.Sender{}, WhatsAppDefaults: serverWhatsAppConfig(),
	})
	mux.Handle("/api/orcamento-pdf", httpapi.BudgetPDFHandler{Supabase: accountsClient})
	mux.Handle("/api/orcamento-whatsapp", httpapi.BudgetWhatsAppHandler{Supabase: accountsClient, Sender: whatsapp.Sender{}, Defaults: serverWhatsAppConfig()})
	mux.Handle("/api/documentos", httpapi.DocumentsHandler{Supabase: accountsClient})
	mux.Handle("/api/notificacoes", httpapi.NotificationsHandler{Supabase: accountsClient, AndroidSender: androidPushSender, IOSSender: iosPushSender, Sender: webPushSender})
	mux.Handle("/api/whatsapp", httpapi.WhatsAppHandler{Supabase: accountsClient, Sender: whatsapp.Sender{}, Defaults: serverWhatsAppConfig(), Direct: directSender})
	mux.Handle("/api/whatsapp/fila", whatsappqueue.HTTPHandler{Supabase: accountsClient, SyncMaintenance: cronHandler.SyncMaintenance})
	// Inbox (Fase 3, W-08): the Go service posts message.received
	// webhooks here (HMAC with WHATSAPP_WEBHOOK_SECRET, same value as
	// WEBHOOK_SECRET on the service); the team reads them back at
	// /api/whatsapp/recebidas. Both need the whatsapp_received_messages
	// table (migration pending — see the Fase 3 report).
	mux.Handle("/api/whatsapp/webhook", httpapi.WhatsAppWebhookHandler{Supabase: accountsClient, WebhookSecret: configuredValue("WHATSAPP_WEBHOOK_SECRET")})
	mux.Handle("/api/whatsapp/recebidas", httpapi.WhatsAppInboxHandler{Supabase: accountsClient})
	mux.Handle("/d/", httpapi.ShortDocumentHandler{Supabase: accountsClient})
	mux.HandleFunc("/api/calendario-ics", func(w http.ResponseWriter, r *http.Request) {
		client, err := serverSupabaseClient()
		if err != nil {
			http.Error(w, "Serviço de calendário indisponível", http.StatusInternalServerError)
			return
		}
		client.ServeCalendarFeed(w, r)
	})
	mux.Handle("/api/calendario-ics/token", httpapi.CalendarFeedTokensHandler{Supabase: accountsClient})

}

// apiHealthResponse é o corpo de /api/health. Push traz o estado do push
// por plataforma (O-20): "disabled" (sem credenciais), "configured"
// (sender pronto) ou "error" (credenciais presentes mas inválidas).
// Database, WhatsApp e Cron (O-27): "disabled" (não configurado),
// "configured" (configurado, sem sonda — cron), "ok" (sonda 2xx) ou
// "unreachable" (configurado mas a sonda falhou).
type apiHealthResponse struct {
	Status   string        `json:"status"`
	Push     apiPushStatus `json:"push"`
	Database string        `json:"database"`
	WhatsApp string        `json:"whatsapp"`
	Cron     string        `json:"cron"`
}

type apiPushStatus struct {
	Android string `json:"android"`
	IOS     string `json:"ios"`
	Web     string `json:"web"`
}

// apiVersionResponse é o corpo de /api/version. Commit vazio é omitido
// (a Vercel só injeta VERCEL_GIT_COMMIT_SHA no deploy; localmente ele não
// existe e nenhum SHA é inventado).
type apiVersionResponse struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
}

func writeAPIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func serverListenAddress() string {
	port := strings.TrimSpace(configuredValue("PORT"))
	if port == "" {
		return ":8080"
	}
	if strings.HasPrefix(port, ":") {
		return port
	}
	return ":" + port
}

func registerAppRoutes() {
	app.Route("/", func() app.Composer { return &serviceCatalogPage{} })
}

// RunBrowser initializes the shared go-app routes and starts the browser-side
// WebAssembly application. Native servers use RunServer instead.
func RunBrowser() {
	registerAppRoutes()
	app.RunWhenOnBrowser()
}

// brandNavy é a única constante do azul de marca (L-07): ThemeColor e
// BackgroundColor do shell, o manifest público, o theme-color das páginas
// estáticas e a variável CSS --brand-navy em inovar.css usam este valor.
// Os azuis divergentes #071124 e #0b1329 foram eliminados.
const brandNavy = "#0B2D4E"

// Apresentação da marca (L-10): uma única fonte para cada forma do nome.
// brandName é o produto; brandCompany é a empresa; brandWordmark é o
// logotipo em caixa alta do cabeçalho e do diálogo de login, sempre
// acompanhado do subtítulo "REFRIGERAÇÃO & CLIMATIZAÇÃO";
// brandCompanyUpper é a empresa em caixa alta, só para eyebrows
// ("SEÇÃO • INOVAR REFRIGERAÇÃO").
const (
	brandName         = "InovarApp"
	brandCompany      = "Inovar Refrigeração"
	brandWordmark     = "INOVAR APP"
	brandCompanyUpper = "INOVAR REFRIGERAÇÃO"
)

func newAppHandler() *app.Handler {
	appVersion := frontendAssetVersion(webRoot(), configuredValue("APP_VERSION"))
	resources := newPWAResources(webRoot(), appVersion)
	// Domínio canônico do site (sem esquema): usado para og:url, og:image,
	// canonical e JSON-LD. Sem domínio customizado, é o domínio Vercel.
	// Sobrescrever com APP_DOMAIN se um domínio próprio for configurado.
	domain := configuredValue("APP_DOMAIN")
	if domain == "" {
		domain = "inovarapp.vercel.app"
	}
	// JSON-LD da organização (logo nas buscas): a marca já existe no repo
	// (favicon.svg / icon-512.png — floco amarelo sobre #0B2D4E); nenhum
	// logo novo foi desenhado. A URL do logo é absoluta e servida pelo app.
	organizationJSONLD := `<script type="application/ld+json">{"@context":"https://schema.org","@type":"Organization","name":"` + brandCompany + `","url":"https://` + domain + `/","logo":"https://` + domain + `/web/icon-512.png","description":"Portal técnico e do cliente da ` + brandCompany + `: serviços, orçamentos com assinatura desenhada, histórico e garantias."}</script>`
	// Metas sociais (L-01): o go-app não emite twitter:card, og:site_name,
	// og:locale nem canonical, então vão em RawHeaders com URLs absolutas
	// montadas a partir do mesmo domínio canônico de og:url/og:image.
	// A imagem é a composição 1200×630 gerada a partir do logo de marca
	// (scripts/generate-og-image.py); summary_large_image exige 1200×630.
	// O favicon.ico (L-06) vai aqui porque o go-app só linka o SVG:
	// o .ico é o fallback para navegadores/leitores que não usam SVG.
	socialMeta := `<meta name="twitter:card" content="summary_large_image">` + "\n" +
		`<link rel="icon" type="image/x-icon" href="/favicon.ico">` + "\n" +
		`<meta name="twitter:title" content="` + brandName + ` • ` + brandCompany + `">` + "\n" +
		`<meta name="twitter:description" content="Portal técnico e do cliente da Inovar: serviços, orçamentos com assinatura desenhada, histórico e garantias.">` + "\n" +
		`<meta name="twitter:image" content="https://` + domain + `/web/og-image.png">` + "\n" +
		`<meta property="og:site_name" content="` + brandCompany + `">` + "\n" +
		`<meta property="og:locale" content="pt_BR">` + "\n" +
		`<link rel="canonical" href="https://` + domain + `/">`
	// Vercel Web Analytics + Speed Insights (Hobby: 50.000 eventos/mês
	// e 10.000 eventos/30 dias). Os scripts vão em RawHeaders, NÃO em
	// Scripts: o go-app inclui Scripts no pré-cache do service worker
	// (cache.addAll), e enquanto os produtos não estiverem habilitados
	// nas Settings do projeto Vercel a Vercel responde 404 nesses
	// caminhos — um 404 faz a instalação do worker falhar e o offline/
	// PWA fica quebrado até o próximo deploy. Em RawHeaders os scripts
	// carregam com defer normalmente, sem entrar no pré-cache e sem
	// depender da ordem entre deploy e habilitação no painel. Os scripts
	// sozinhos não coletam nada — habilitar os dois produtos no painel
	// continua necessário (ação no painel, sem redeploy obrigatório).
	vercelAnalyticsScripts := `<script src="/_vercel/insights/script.js" defer></script>` + "\n" + `<script src="/_vercel/speed-insights/script.js" defer></script>`
	return &app.Handler{
		Name:      brandName + " • " + brandCompany,
		ShortName: brandName,
		Icon: app.Icon{
			Default: "/web/icon-192.png",
			Large:   "/web/icon-512.png",
			SVG:     "/web/favicon.svg",
			// O go-app usa Icon.Maskable tanto para o "purpose: maskable" do
			// manifest gerado quanto para o link apple-touch-icon. Apontar
			// para o 180×180 opaco deixa o link iOS correto; o manifest
			// servido em produção é o público (public/manifest.webmanifest),
			// que declara o icon-512-maskable.png dedicado como maskable.
			Maskable: "/web/apple-touch-icon.png",
		},
		Title:       brandName + " • " + brandCompany,
		Description: "Portal técnico e do cliente da Inovar: serviços, orçamentos com assinatura desenhada, histórico e garantias.",
		Author:      brandCompany,
		// Domain/Image preenchem og:url e og:image (antes ficavam
		// literalmente "https://" porque Domain e Image eram vazios).
		// Image é a composição OG 1200×630 (L-01), não o ícone 512×512.
		Domain:            domain,
		Image:             "/web/og-image.png",
		Lang:              "pt-BR",
		ThemeColor:        brandNavy,
		RawHeaders:        []string{organizationJSONLD, socialMeta, vercelAnalyticsScripts},
		BackgroundColor:   brandNavy,
		LoadingLabel:      "Carregando " + brandName + "…",
		WasmContentLength: webAssemblyContentLength(),
		Styles:            []string{resources.Resolve("/web/inovar.css")},
		Scripts: []string{
			"/web/clean-auth-query.js",
		},
		// O go-app já pré-caching /web/app.wasm por padrão no worker
		// (makeAppWorkerJS); listá-lo aqui também duplicava a entrada no
		// resourcesToCache (a versão com ?v= do Resolve não deduplicava
		// com a sem query). Os demais recursos continuam explícitos.
		CacheableResources: []string{"/web/apple-touch-icon.png", "/web/favicon.svg", "/web/icon-512-maskable.png"},
		Version:            appVersion,
		StartURL:           "/",
		Resources:          resources,
		Env:                publicSupabaseEnvironment(),
	}
}

func webAssemblyContentLength() string {
	info, err := os.Stat(filepath.Join(webRoot(), "web", "app.wasm"))
	if err != nil || info.Size() <= 0 {
		return ""
	}
	return strconv.FormatInt(info.Size(), 10)
}
