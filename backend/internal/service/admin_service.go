package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"ticket-katon-backend/internal/domain"
	"ticket-katon-backend/internal/repository"
)

var (
	ErrAdminForbidden = errors.New("you do not have access to this resource")
	ErrAdminConflict  = errors.New("conflict")
)

// Bangladesh has no daylight saving, so a fixed offset is enough.
var bdt = time.FixedZone("BDT", 6*60*60)

type AdminService struct {
	repo repository.AdminRepository
}

func NewAdminService(repo repository.AdminRepository) *AdminService {
	return &AdminService{repo: repo}
}

// scopeOperator returns the operator a caller is limited to (nil = no limit, i.e. SUPER_ADMIN).
func (s *AdminService) scopeOperator(ctx context.Context, userID string, role domain.UserRole) (*string, error) {
	if role == domain.RoleSuperAdmin {
		return nil, nil
	}
	if role != domain.RoleOperatorAdmin {
		return nil, ErrAdminForbidden
	}
	operatorID, err := s.repo.GetOperatorIDForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if operatorID == nil {
		return nil, ErrAdminForbidden
	}
	return operatorID, nil
}

func (s *AdminService) ListVehicles(ctx context.Context, userID string, role domain.UserRole) ([]domain.AdminVehicle, error) {
	scope, err := s.scopeOperator(ctx, userID, role)
	if err != nil {
		return nil, err
	}
	return s.repo.ListVehicles(ctx, scope)
}

func (s *AdminService) ListRoutes(ctx context.Context) ([]domain.AdminRoute, error) {
	return s.repo.ListRoutes(ctx)
}

func (s *AdminService) ListTrips(ctx context.Context, userID string, role domain.UserRole) ([]domain.AdminTrip, error) {
	scope, err := s.scopeOperator(ctx, userID, role)
	if err != nil {
		return nil, err
	}
	return s.repo.ListUpcomingTrips(ctx, scope, 100)
}

func parseAdminTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, bdt); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid time %q", value)
}

// CreateTrip validates the request, builds the seat inventory from the vehicle's layout
// and stores the trip together with all of its seats in one transaction.
func (s *AdminService) CreateTrip(
	ctx context.Context,
	userID string,
	role domain.UserRole,
	req *domain.CreateTripRequest,
) (*domain.CreateTripResponse, error) {
	scope, err := s.scopeOperator(ctx, userID, role)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.VehicleID) == "" || strings.TrimSpace(req.RouteID) == "" {
		return nil, &ValidationError{"vehicle_id and route_id are required"}
	}
	departure, err := parseAdminTime(req.DepartureTime)
	if err != nil {
		return nil, &ValidationError{"departure_time must look like 2026-10-25T08:00"}
	}
	arrival, err := parseAdminTime(req.ArrivalTime)
	if err != nil {
		return nil, &ValidationError{"arrival_time must look like 2026-10-25T15:00"}
	}
	if !departure.After(time.Now()) {
		return nil, &ValidationError{"departure time must be in the future"}
	}
	if !arrival.After(departure) {
		return nil, &ValidationError{"arrival time must be after departure time"}
	}
	if arrival.Sub(departure) > 48*time.Hour {
		return nil, &ValidationError{"a trip cannot be longer than 48 hours"}
	}
	if req.BaseFare < 1 || req.BaseFare > 100000 {
		return nil, &ValidationError{"base fare must be between 1 and 100000 BDT"}
	}

	vehicle, err := s.repo.GetVehicle(ctx, req.VehicleID)
	if err != nil {
		if errors.Is(err, repository.ErrReferenceNotFound) {
			return nil, &ValidationError{"selected vehicle does not exist"}
		}
		return nil, err
	}
	if scope != nil && vehicle.OperatorID != *scope {
		return nil, ErrAdminForbidden
	}

	seats, err := buildSeatPlan(vehicle.Type, vehicle.SeatLayoutConfig, req.BaseFare)
	if err != nil {
		return nil, &ValidationError{err.Error()}
	}

	tripID, err := s.repo.CreateTripWithSeats(ctx, vehicle.ID, req.RouteID, departure, arrival, req.BaseFare, seats)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrTripOverlap):
			return nil, fmt.Errorf("%w: this vehicle already has a trip in that time window", ErrAdminConflict)
		case errors.Is(err, repository.ErrReferenceNotFound):
			return nil, &ValidationError{"selected route does not exist"}
		}
		return nil, err
	}

	return &domain.CreateTripResponse{TripID: tripID, SeatsCreated: len(seats)}, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// buildSeatPlan creates the seat list for a trip. Seat numbers and classes follow
// backend/scripts/seed.sql, so seats created here look the same as seeded ones.
// Keep the two in sync.
func buildSeatPlan(vtype domain.TransportType, layout map[string]any, baseFare float64) ([]domain.SeatSpec, error) {
	switch vtype {
	case domain.TransportBus:
		perRow := 4
		if t, _ := layout["type"].(string); t == "2x1" {
			perRow = 3
		}
		class, _ := layout["class"].(string)
		if class == "" {
			class = "AC_CHAIR"
		}
		if class != "AC_CHAIR" && class != "NON_AC_CHAIR" {
			return nil, errors.New("bus class must be AC_CHAIR or NON_AC_CHAIR")
		}
		var seats []domain.SeatSpec
		for row := 0; row < 10; row++ {
			for n := 1; n <= perRow; n++ {
				seats = append(seats, domain.SeatSpec{
					SeatNumber:  fmt.Sprintf("%c%d", 'A'+row, n),
					DeckOrClass: class,
					Fare:        round2(baseFare * busFareMultiplier(class)),
				})
			}
		}
		return seats, nil

	case domain.TransportTrain:
		coaches, _ := layout["coaches"].([]any)
		if len(coaches) == 0 {
			return nil, errors.New("this train has no coaches configured")
		}
		var seats []domain.SeatSpec
		for _, c := range coaches {
			coach, _ := c.(map[string]any)
			name, _ := coach["coach_name"].(string)
			class, _ := coach["class"].(string)
			total, _ := coach["total_seats"].(float64)
			if strings.TrimSpace(name) == "" || strings.TrimSpace(class) == "" || total < 1 || total > 200 {
				return nil, errors.New("this train has an invalid coach configuration")
			}
			mult := trainFareMultiplier(class)
			if mult == 0 {
				return nil, fmt.Errorf("unsupported train class %q", class)
			}
			for n := 1; n <= int(total); n++ {
				seats = append(seats, domain.SeatSpec{
					SeatNumber:  fmt.Sprintf("%s-%d", name, n),
					DeckOrClass: class,
					Fare:        round2(baseFare * mult),
				})
			}
		}
		return seats, nil

	case domain.TransportLaunch:
		groups := []struct {
			prefix      string
			first, last int
			class       string
			mult        float64
		}{
			{"DECK-", 1, 40, "DECK", 1.0},
			{"CABIN-", 201, 208, "CABIN_SINGLE", 2.0},
			{"CABIN-", 301, 304, "CABIN_DOUBLE", 3.5},
			{"CABIN-", 401, 402, "VIP_CABIN", 5.0},
			{"CABIN-", 501, 502, "AC_CABIN", 4.5},
		}
		var seats []domain.SeatSpec
		for _, g := range groups {
			for n := g.first; n <= g.last; n++ {
				seats = append(seats, domain.SeatSpec{
					SeatNumber:  fmt.Sprintf("%s%d", g.prefix, n),
					DeckOrClass: g.class,
					Fare:        round2(baseFare * g.mult),
				})
			}
		}
		return seats, nil
	}

	return nil, fmt.Errorf("trips for %s vehicles are not supported in this demo", vtype)
}

func busFareMultiplier(class string) float64 {
	if class == "NON_AC_CHAIR" {
		return 0.85
	}
	return 1
}

func trainFareMultiplier(class string) float64 {
	switch class {
	case "SHOVON_CHAIR":
		return 1
	case "SNIGDHA", "AC_SEAT":
		return 1.4
	case "CABIN":
		return 2.5
	case "AC_BERTH":
		return 2.2
	default:
		return 0
	}
}

var (
	spacesRe    = regexp.MustCompile(`\s+`)
	cityRe      = regexp.MustCompile(`^\p{L}[\p{L} .'\-]*$`)
	regNoRe     = regexp.MustCompile(`^[A-Z0-9][A-Z0-9 \-./]{2,29}$`)
	coachNameRe = regexp.MustCompile(`^[A-Z]{1,4}$`)
)

func cleanSpaces(s string) string {
	return spacesRe.ReplaceAllString(strings.TrimSpace(s), " ")
}

func (s *AdminService) ListOperators(ctx context.Context, userID string, role domain.UserRole) ([]domain.AdminOperator, error) {
	scope, err := s.scopeOperator(ctx, userID, role)
	if err != nil {
		return nil, err
	}
	return s.repo.ListOperators(ctx, scope)
}

// CreateRoute adds a route. Routes are shared by all operators, so both admin roles may add them.
func (s *AdminService) CreateRoute(
	ctx context.Context,
	userID string,
	role domain.UserRole,
	req *domain.CreateRouteRequest,
) (*domain.AdminRoute, error) {
	if _, err := s.scopeOperator(ctx, userID, role); err != nil {
		return nil, err
	}

	origin := cleanSpaces(req.OriginCity)
	destination := cleanSpaces(req.DestinationCity)
	for _, city := range []string{origin, destination} {
		if n := utf8.RuneCountInString(city); n < 2 || n > 60 || !cityRe.MatchString(city) {
			return nil, &ValidationError{"city names must be 2 to 60 letters (spaces, dots, hyphens and apostrophes are allowed)"}
		}
	}
	if strings.EqualFold(origin, destination) {
		return nil, &ValidationError{"origin and destination cannot be the same"}
	}

	route, err := s.repo.CreateRoute(ctx, origin, destination)
	if err != nil {
		if errors.Is(err, repository.ErrAlreadyExists) {
			return nil, fmt.Errorf("%w: this route already exists", ErrAdminConflict)
		}
		return nil, err
	}
	return route, nil
}

// buildLayoutConfig turns the request into the JSON stored in vehicles.seat_layout_config.
// The shapes match what buildSeatPlan (and backend/scripts/seed.sql) use.
func buildLayoutConfig(req *domain.CreateVehicleRequest) (map[string]any, error) {
	switch req.Type {
	case domain.TransportBus:
		layout := strings.TrimSpace(req.BusLayout)
		if layout == "" {
			layout = "2x2"
		}
		if layout != "2x2" && layout != "2x1" {
			return nil, errors.New("bus layout must be 2x2 or 2x1")
		}
		class := strings.ToUpper(strings.TrimSpace(req.BusClass))
		if class == "" {
			class = "AC_CHAIR"
		}
		if class != "AC_CHAIR" && class != "NON_AC_CHAIR" {
			return nil, errors.New("bus class must be AC_CHAIR or NON_AC_CHAIR")
		}
		return map[string]any{"type": layout, "class": class}, nil

	case domain.TransportLaunch:
		return map[string]any{"type": "cabin_and_deck"}, nil

	case domain.TransportTrain:
		if len(req.Coaches) < 1 || len(req.Coaches) > 12 {
			return nil, errors.New("a train needs between 1 and 12 coaches")
		}
		seen := map[string]bool{}
		coaches := make([]any, 0, len(req.Coaches))
		for _, c := range req.Coaches {
			name := strings.ToUpper(strings.TrimSpace(c.CoachName))
			if !coachNameRe.MatchString(name) {
				return nil, errors.New("coach names must be 1 to 4 letters, like KA or KHA")
			}
			if seen[name] {
				return nil, fmt.Errorf("coach %s is listed twice", name)
			}
			seen[name] = true

			class := strings.ToUpper(strings.TrimSpace(c.Class))
			if trainFareMultiplier(class) == 0 {
				return nil, errors.New("coach class must be SNIGDHA, SHOVON_CHAIR, AC_SEAT, AC_BERTH or CABIN")
			}
			layout := strings.TrimSpace(c.Layout)
			if layout == "" {
				layout = "2x2"
			}
			if layout != "2x2" && layout != "2x3" {
				return nil, errors.New("coach layout must be 2x2 or 2x3")
			}
			if c.TotalSeats < 1 || c.TotalSeats > 120 {
				return nil, errors.New("each coach needs between 1 and 120 seats")
			}
			coaches = append(coaches, map[string]any{
				"coach_name":  name,
				"class":       class,
				"layout":      layout,
				"total_seats": float64(c.TotalSeats),
			})
		}
		return map[string]any{"coaches": coaches}, nil
	}

	return nil, fmt.Errorf("vehicles of type %q are not supported in this demo", req.Type)
}

// CreateVehicle adds a bus, launch or train for an operator. An operator admin can only add
// vehicles to their own operator, and the vehicle type must match the operator's type.
func (s *AdminService) CreateVehicle(
	ctx context.Context,
	userID string,
	role domain.UserRole,
	req *domain.CreateVehicleRequest,
) (*domain.AdminVehicle, error) {
	scope, err := s.scopeOperator(ctx, userID, role)
	if err != nil {
		return nil, err
	}

	operatorID := strings.TrimSpace(req.OperatorID)
	if scope != nil {
		if operatorID != "" && operatorID != *scope {
			return nil, ErrAdminForbidden
		}
		operatorID = *scope
	}
	if operatorID == "" {
		return nil, &ValidationError{"operator_id is required"}
	}

	registrationNo := strings.ToUpper(cleanSpaces(req.RegistrationNo))
	if !regNoRe.MatchString(registrationNo) {
		return nil, &ValidationError{"registration number must be 3 to 30 characters (letters, digits, space, - . /)"}
	}

	operator, err := s.repo.GetOperator(ctx, operatorID)
	if err != nil {
		if errors.Is(err, repository.ErrReferenceNotFound) {
			return nil, &ValidationError{"selected operator does not exist"}
		}
		return nil, err
	}
	if req.Type != operator.Type {
		return nil, &ValidationError{fmt.Sprintf("%s runs %s services, so it can only have %s vehicles",
			operator.Name, operator.Type, operator.Type)}
	}

	layout, err := buildLayoutConfig(req)
	if err != nil {
		return nil, &ValidationError{err.Error()}
	}
	// Make sure trips can be created from this layout later.
	if _, err := buildSeatPlan(req.Type, layout, 1); err != nil {
		return nil, &ValidationError{err.Error()}
	}
	layoutJSON, err := json.Marshal(layout)
	if err != nil {
		return nil, err
	}

	id, err := s.repo.CreateVehicle(ctx, operator.ID, registrationNo, req.Type, string(layoutJSON))
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrAlreadyExists):
			return nil, fmt.Errorf("%w: a vehicle with this registration number already exists", ErrAdminConflict)
		case errors.Is(err, repository.ErrReferenceNotFound):
			return nil, &ValidationError{"selected operator does not exist"}
		}
		return nil, err
	}

	return s.repo.GetVehicle(ctx, id)
}

// requireSuperAdmin: only a super admin may manage operators and their admins.
func requireSuperAdmin(role domain.UserRole) error {
	if role != domain.RoleSuperAdmin {
		return ErrAdminForbidden
	}
	return nil
}

func (s *AdminService) CreateOperator(
	ctx context.Context,
	role domain.UserRole,
	req *domain.CreateOperatorRequest,
) (*domain.AdminOperator, error) {
	if err := requireSuperAdmin(role); err != nil {
		return nil, err
	}

	name := cleanSpaces(req.Name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 80 {
		return nil, &ValidationError{"operator name must be 2 to 80 characters"}
	}
	switch req.Type {
	case domain.TransportBus, domain.TransportLaunch, domain.TransportTrain:
	default:
		return nil, &ValidationError{"operator type must be BUS, LAUNCH or TRAIN"}
	}
	phone, ok := normalizeBDPhone(req.ContactPhone)
	if !ok {
		return nil, &ValidationError{"please enter a valid Bangladeshi contact number, like 01712345678"}
	}

	op, err := s.repo.CreateOperator(ctx, name, req.Type, phone)
	if err != nil {
		if errors.Is(err, repository.ErrAlreadyExists) {
			return nil, fmt.Errorf("%w: an operator with this name already exists", ErrAdminConflict)
		}
		return nil, err
	}
	return op, nil
}

func (s *AdminService) ListOperatorAdmins(ctx context.Context, role domain.UserRole) ([]domain.AdminOperatorAdmin, error) {
	if err := requireSuperAdmin(role); err != nil {
		return nil, err
	}
	return s.repo.ListOperatorAdmins(ctx)
}

// CreateOperatorAdmin makes someone an admin of an operator. If an account with that email
// already exists and is a plain passenger, it is promoted (they sign in again to get the new
// role). Otherwise a new, already-verified account is created with the given password.
func (s *AdminService) CreateOperatorAdmin(
	ctx context.Context,
	role domain.UserRole,
	req *domain.CreateOperatorAdminRequest,
) (*domain.OperatorAdminResult, error) {
	if err := requireSuperAdmin(role); err != nil {
		return nil, err
	}

	email := normalizeEmail(req.Email)
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return nil, &ValidationError{"please enter a valid email address"}
	}
	if strings.TrimSpace(req.OperatorID) == "" {
		return nil, &ValidationError{"please select an operator"}
	}
	if _, err := s.repo.GetOperator(ctx, strings.TrimSpace(req.OperatorID)); err != nil {
		if errors.Is(err, repository.ErrReferenceNotFound) {
			return nil, &ValidationError{"selected operator does not exist"}
		}
		return nil, err
	}
	operatorID := strings.TrimSpace(req.OperatorID)

	existing, err := s.repo.FindUserForAdmin(ctx, email)
	switch {
	case err == nil:
		if existing.Role != domain.RoleCustomer {
			return nil, fmt.Errorf("%w: this account is already an admin", ErrAdminConflict)
		}
		if err := s.repo.PromoteToOperatorAdmin(ctx, existing.ID, operatorID); err != nil {
			if errors.Is(err, repository.ErrAlreadyExists) {
				return nil, fmt.Errorf("%w: this account is already an admin", ErrAdminConflict)
			}
			return nil, err
		}
		return &domain.OperatorAdminResult{
			Mode:   "promoted",
			UserID: existing.ID,
			Notice: "The existing account is now an operator admin. They must sign out and sign in again to see the admin portal.",
		}, nil

	case !errors.Is(err, domain.ErrNotFound):
		return nil, err
	}

	// New account.
	fullName := cleanSpaces(req.FullName)
	if n := utf8.RuneCountInString(fullName); n < 2 || n > 100 {
		return nil, &ValidationError{"full name must be 2 to 100 characters"}
	}
	phone, ok := normalizeBDPhone(req.Phone)
	if !ok {
		return nil, &ValidationError{"please enter a valid Bangladeshi mobile number, like 01712345678"}
	}
	if msg := passwordProblem(req.Password); msg != "" {
		return nil, &ValidationError{msg}
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	id, err := s.repo.CreateOperatorAdminUser(ctx, operatorID, fullName, email, phone, string(hashed))
	if err != nil {
		if errors.Is(err, repository.ErrAlreadyExists) {
			return nil, fmt.Errorf("%w: this email or mobile number is already registered", ErrAdminConflict)
		}
		return nil, err
	}
	return &domain.OperatorAdminResult{
		Mode:   "created",
		UserID: id,
		Notice: "Account created. Share the email and the password you set with the new admin.",
	}, nil
}

func (s *AdminService) RemoveOperatorAdmin(ctx context.Context, role domain.UserRole, userID string) error {
	if err := requireSuperAdmin(role); err != nil {
		return err
	}
	if err := s.repo.DemoteOperatorAdmin(ctx, strings.TrimSpace(userID)); err != nil {
		if errors.Is(err, repository.ErrReferenceNotFound) {
			return &ValidationError{"that operator admin was not found"}
		}
		return err
	}
	return nil
}
