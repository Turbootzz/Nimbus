package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/nimbus/backend/internal/models"
	"github.com/nimbus/backend/internal/testutil"
)

// setupGroupTestDB has two users, user-1 and user-2
func setupGroupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	seedUser(t, db, "user-1")
	seedUser(t, db, "user-2")
	return db
}

// createGroupDirectly inserts a group as given, for a test that needs its
// position: Create gives the next one. An empty BoardID is the user's
// default board.
func createGroupDirectly(t *testing.T, db *sql.DB, group *models.Group) {
	t.Helper()
	if group.BoardID == "" {
		group.BoardID = defaultBoardOf(t, db, group.UserID)
	}
	_, err := db.Exec(`
		INSERT INTO groups (id, user_id, name, color, position, is_default, monitoring_enabled, created_at, updated_at, board_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		group.ID, group.UserID, group.Name, group.Color, group.Position,
		group.IsDefault, group.MonitoringEnabled, group.CreatedAt, group.UpdatedAt, group.BoardID,
	)
	if err != nil {
		t.Fatalf("Failed to create group directly: %v", err)
	}
}

// createGroups stores the groups with the repository, which gives each the
// next position of its user
func createGroups(t *testing.T, repo *GroupRepository, groups ...*models.Group) {
	t.Helper()
	for _, g := range groups {
		if err := repo.Create(context.Background(), g); err != nil {
			t.Fatalf("Failed to create group: %v", err)
		}
	}
}

func TestGroupRepository_GetByID(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test group
	testGroup := &models.Group{
		UserID:    testutil.ID("user-1"),
		Name:      "Test Group",
		Color:     "#ff0000",
		Position:  0,
		IsDefault: false,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	createGroups(t, repo, testGroup)

	tests := []struct {
		name      string
		id        string
		wantErr   bool
		expectNil bool
	}{
		{
			name:      "Get existing group",
			id:        testGroup.ID,
			wantErr:   false,
			expectNil: false,
		},
		{
			name:      "Get non-existent group",
			id:        testutil.ID("non-existent"),
			wantErr:   true,
			expectNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			group, err := repo.GetByID(ctx, tt.id)
			if (err != nil) != tt.wantErr {
				t.Errorf("GetByID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.expectNil && group != nil {
				t.Errorf("GetByID() expected nil group, got %v", group)
			}
			if !tt.expectNil && group == nil {
				t.Error("GetByID() expected group, got nil")
			}
			if !tt.expectNil && group != nil {
				if group.ID != testGroup.ID {
					t.Errorf("GetByID() ID = %v, want %v", group.ID, testGroup.ID)
				}
				if group.Name != testGroup.Name {
					t.Errorf("GetByID() Name = %v, want %v", group.Name, testGroup.Name)
				}
				if group.Color != testGroup.Color {
					t.Errorf("GetByID() Color = %v, want %v", group.Color, testGroup.Color)
				}
			}
		})
	}
}

func TestGroupRepository_GetAllByUserID(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test groups for different users
	groups := []*models.Group{
		{
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Group 1",
			Color:     "#ff0000",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Group 2",
			Color:     "#00ff00",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			UserID:    testutil.ID("user-2"),
			Name:      "User 2 Group 1",
			Color:     "#0000ff",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	createGroups(t, repo, groups...)

	tests := []struct {
		name          string
		userID        string
		expectedCount int
	}{
		{
			name:          "Get groups for user with 2 groups",
			userID:        testutil.ID("user-1"),
			expectedCount: 2,
		},
		{
			name:          "Get groups for user with 1 group",
			userID:        testutil.ID("user-2"),
			expectedCount: 1,
		},
		{
			name:          "Get groups for user with no groups",
			userID:        testutil.ID("user-3"),
			expectedCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := repo.GetAllByUserID(ctx, tt.userID)
			if err != nil {
				t.Errorf("GetAllByUserID() error = %v", err)
				return
			}
			if len(result) != tt.expectedCount {
				t.Errorf("GetAllByUserID() returned %d groups, want %d", len(result), tt.expectedCount)
			}
			// Verify user isolation
			for _, g := range result {
				if g.UserID != tt.userID {
					t.Errorf("GetAllByUserID() returned group with UserID %v, want %v", g.UserID, tt.userID)
				}
			}
		})
	}
}

func TestGroupRepository_GetAllByUserID_OrderedByPosition(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	groups := []*models.Group{
		{
			ID:        testutil.ID("group-1"),
			UserID:    testutil.ID("user-1"),
			Name:      "Third",
			Color:     "#ff0000",
			Position:  2,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:        testutil.ID("group-2"),
			UserID:    testutil.ID("user-1"),
			Name:      "First",
			Color:     "#00ff00",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now().Add(1 * time.Second),
			UpdatedAt: time.Now().Add(1 * time.Second),
		},
		{
			ID:        testutil.ID("group-3"),
			UserID:    testutil.ID("user-1"),
			Name:      "Second",
			Color:     "#0000ff",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now().Add(2 * time.Second),
			UpdatedAt: time.Now().Add(2 * time.Second),
		},
	}

	for _, g := range groups {
		createGroupDirectly(t, db, g)
	}

	result, err := repo.GetAllByUserID(ctx, testutil.ID("user-1"))
	if err != nil {
		t.Fatalf("GetAllByUserID() error = %v", err)
	}

	if len(result) != 3 {
		t.Fatalf("GetAllByUserID() returned %d groups, want 3", len(result))
	}

	expectedOrder := []string{"First", "Second", "Third"}
	for i, expected := range expectedOrder {
		if result[i].Name != expected {
			t.Errorf("GetAllByUserID() group[%d] name = %v, want %v", i, result[i].Name, expected)
		}
	}

	for i := 0; i < len(result)-1; i++ {
		if result[i].Position > result[i+1].Position {
			t.Errorf("GetAllByUserID() not ordered by position: %d > %d", result[i].Position, result[i+1].Position)
		}
	}
}

func TestGroupRepository_GetDefaultByUserID(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create groups - one default, one not
	groups := []*models.Group{
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Default Group",
			Color:     "#6366f1",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Regular Group",
			Color:     "#ff0000",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	createGroups(t, repo, groups...)

	tests := []struct {
		name    string
		userID  string
		wantErr bool
		wantID  string
	}{
		{
			name:    "Get default group for user with default",
			userID:  testutil.ID("user-1"),
			wantErr: false,
			wantID:  groups[0].ID,
		},
		{
			name:    "Get default group for user without default",
			userID:  testutil.ID("user-2"),
			wantErr: true,
			wantID:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			group, err := repo.GetDefaultByUserID(ctx, tt.userID)
			if (err != nil) != tt.wantErr {
				t.Errorf("GetDefaultByUserID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && group.ID != tt.wantID {
				t.Errorf("GetDefaultByUserID() ID = %v, want %v", group.ID, tt.wantID)
			}
			if !tt.wantErr && !group.IsDefault {
				t.Error("GetDefaultByUserID() returned non-default group")
			}
		})
	}
}

func TestGroupRepository_Update(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test group
	testGroup := &models.Group{
		UserID:    testutil.ID("user-1"),
		Name:      "Original Name",
		Color:     "#ff0000",
		Position:  0,
		IsDefault: false,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	createGroups(t, repo, testGroup)

	tests := []struct {
		name    string
		group   *models.Group
		wantErr bool
	}{
		{
			name: "Update existing group",
			group: &models.Group{
				ID:        testGroup.ID,
				UserID:    testutil.ID("user-1"),
				Name:      "Updated Name",
				Color:     "#00ff00",
				TileStyle: models.TileStyleCards,
				UpdatedAt: time.Now(),
			},
			wantErr: false,
		},
		{
			name: "Update non-existent group",
			group: &models.Group{
				ID:        testutil.ID("non-existent"),
				UserID:    testutil.ID("user-1"),
				Name:      "Name",
				Color:     "#0000ff",
				TileStyle: models.TileStyleCards,
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
		{
			name: "Update with wrong user ID (user isolation check)",
			group: &models.Group{
				ID:        testGroup.ID,
				UserID:    testutil.ID("wrong-user"),
				Name:      "Hacked Name",
				Color:     "#000000",
				TileStyle: models.TileStyleCards,
				UpdatedAt: time.Now(),
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Update(ctx, tt.group)
			// A row that is not there, or not the user's, is not found
			if tt.wantErr && !errors.Is(err, sql.ErrNoRows) || !tt.wantErr && err != nil {
				t.Errorf("Update() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	// Verify update was applied
	updated, err := repo.GetByID(ctx, testGroup.ID)
	if err != nil {
		t.Fatalf("Failed to retrieve updated group: %v", err)
	}
	if updated.Name != "Updated Name" {
		t.Errorf("Update() Name = %v, want %v", updated.Name, "Updated Name")
	}
	if updated.Color != "#00ff00" {
		t.Errorf("Update() Color = %v, want %v", updated.Color, "#00ff00")
	}
}

func TestGroupRepository_Delete(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test groups
	groups := []*models.Group{
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Regular Group",
			Color:     "#ff0000",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Default Group",
			Color:     "#6366f1",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-2"),
			Name:      "Other User Group",
			Color:     "#0000ff",
			Position:  0,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	createGroups(t, repo, groups...)

	tests := []struct {
		name    string
		id      string
		userID  string
		wantErr bool
		errType error
	}{
		{
			name:    "Delete regular group with correct user",
			id:      groups[0].ID,
			userID:  testutil.ID("user-1"),
			wantErr: false,
		},
		{
			name:    "Delete default group (should fail)",
			id:      groups[1].ID,
			userID:  testutil.ID("user-1"),
			wantErr: true,
			errType: ErrCannotDeleteDefaultGroup,
		},
		{
			name:    "Delete group with wrong user (user isolation)",
			id:      groups[2].ID,
			userID:  testutil.ID("user-1"),
			wantErr: true,
		},
		{
			name:    "Delete non-existent group",
			id:      testutil.ID("non-existent"),
			userID:  testutil.ID("user-1"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.Delete(ctx, tt.id, tt.userID, false)
			if (err != nil) != tt.wantErr {
				t.Errorf("Delete() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.errType != nil && err != tt.errType {
				t.Errorf("Delete() error = %v, want %v", err, tt.errType)
			}
		})
	}

	// Verify group-1 was deleted
	_, err := repo.GetByID(ctx, groups[0].ID)
	if err != sql.ErrNoRows {
		t.Error("Delete() did not delete the group")
	}

	// Verify group-2 (default) still exists
	group2, err := repo.GetByID(ctx, groups[1].ID)
	if err != nil {
		t.Error("Delete() deleted default group that shouldn't have been deleted")
	}
	if group2 == nil {
		t.Error("Delete() group-2 (default) should still exist")
	}

	// Verify group-3 still exists (wrong user tried to delete)
	group3, err := repo.GetByID(ctx, groups[2].ID)
	if err != nil {
		t.Error("Delete() deleted group that shouldn't have been deleted")
	}
	if group3 == nil {
		t.Error("Delete() group-3 should still exist")
	}
}

func TestGroupRepository_UpdatePositions(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test groups for multiple users
	groups := []*models.Group{
		{
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Group 1",
			Color:     "#ff0000",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Group 2",
			Color:     "#00ff00",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "User 1 Group 3",
			Color:     "#0000ff",
			Position:  2,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-2"),
			Name:      "User 2 Group 1",
			Color:     "#ffff00",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	createGroups(t, repo, groups...)

	tests := []struct {
		name      string
		userID    string
		positions map[string]int
		wantErr   bool
	}{
		{
			name:   "Reorder groups for user-1",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				groups[0].ID: 2,
				groups[1].ID: 0,
				groups[2].ID: 1,
			},
			wantErr: false,
		},
		{
			name:   "Update single group position",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				groups[0].ID: 5,
			},
			wantErr: false,
		},
		{
			name:   "Attempt to update another user's group (security check)",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				groups[3].ID: 10,
			},
			wantErr: true,
		},
		{
			name:   "Update non-existent group",
			userID: testutil.ID("user-1"),
			positions: map[string]int{
				testutil.ID("non-existent"): 0,
			},
			wantErr: true,
		},
		{
			name:      "Empty positions map",
			userID:    testutil.ID("user-1"),
			positions: map[string]int{},
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := repo.UpdatePositions(ctx, tt.userID, tt.positions)
			if (err != nil) != tt.wantErr {
				t.Errorf("UpdatePositions() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr && len(tt.positions) > 0 {
				for groupID, expectedPos := range tt.positions {
					group, err := repo.GetByID(ctx, groupID)
					if err != nil {
						t.Fatalf("Failed to retrieve group %s: %v", groupID, err)
					}
					if group.Position != expectedPos {
						t.Errorf("UpdatePositions() group %s position = %v, want %v", groupID, group.Position, expectedPos)
					}
				}
			}
		})
	}
}

func TestGroupRepository_UpdatePositions_Transaction(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	groups := []*models.Group{
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Group 1",
			Color:     "#ff0000",
			Position:  0,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			UserID:    testutil.ID("user-1"),
			Name:      "Group 2",
			Color:     "#00ff00",
			Position:  1,
			IsDefault: false,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}

	createGroups(t, repo, groups...)

	// Test transaction rollback
	positions := map[string]int{
		groups[0].ID:                10,
		testutil.ID("non-existent"): 20,
	}

	err := repo.UpdatePositions(ctx, testutil.ID("user-1"), positions)
	if err == nil {
		t.Error("UpdatePositions() expected error for partial invalid update, got nil")
	}

	// Verify rollback
	group1, err := repo.GetByID(ctx, groups[0].ID)
	if err != nil {
		t.Fatalf("Failed to retrieve group-1: %v", err)
	}
	if group1.Position != 0 {
		t.Errorf("UpdatePositions() transaction rollback failed: position = %v, want %v", group1.Position, 0)
	}
}

func TestIsValidHexColor(t *testing.T) {
	tests := []struct {
		name  string
		color string
		want  bool
	}{
		{
			name:  "Valid lowercase hex",
			color: "#ff0000",
			want:  true,
		},
		{
			name:  "Valid uppercase hex",
			color: "#FF0000",
			want:  true,
		},
		{
			name:  "Valid mixed case hex",
			color: "#Ff00aB",
			want:  true,
		},
		{
			name:  "Default group color",
			color: models.DefaultGroupColor,
			want:  true,
		},
		{
			name:  "Missing hash",
			color: "ff0000",
			want:  false,
		},
		{
			name:  "Too short",
			color: "#ff00",
			want:  false,
		},
		{
			name:  "Too long",
			color: "#ff00000",
			want:  false,
		},
		{
			name:  "Invalid characters",
			color: "#gggggg",
			want:  false,
		},
		{
			name:  "Empty string",
			color: "",
			want:  false,
		},
		{
			name:  "RGB format",
			color: "rgb(255,0,0)",
			want:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := models.IsValidHexColor(tt.color)
			if got != tt.want {
				t.Errorf("IsValidHexColor(%q) = %v, want %v", tt.color, got, tt.want)
			}
		})
	}
}

func TestGroup_ToResponse(t *testing.T) {
	now := time.Now()
	group := &models.Group{
		ID:                "group-1",
		UserID:            "user-1",
		Name:              "Test Group",
		Color:             "#ff0000",
		Position:          5,
		IsDefault:         true,
		MonitoringEnabled: true,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	response := group.ToResponse()

	if response.ID != group.ID {
		t.Errorf("ToResponse() ID = %v, want %v", response.ID, group.ID)
	}
	if response.Name != group.Name {
		t.Errorf("ToResponse() Name = %v, want %v", response.Name, group.Name)
	}
	if response.Color != group.Color {
		t.Errorf("ToResponse() Color = %v, want %v", response.Color, group.Color)
	}
	if response.Position != group.Position {
		t.Errorf("ToResponse() Position = %v, want %v", response.Position, group.Position)
	}
	if response.IsDefault != group.IsDefault {
		t.Errorf("ToResponse() IsDefault = %v, want %v", response.IsDefault, group.IsDefault)
	}
	if response.MonitoringEnabled != group.MonitoringEnabled {
		t.Errorf("ToResponse() MonitoringEnabled = %v, want %v", response.MonitoringEnabled, group.MonitoringEnabled)
	}
	if response.CreatedAt != group.CreatedAt {
		t.Errorf("ToResponse() CreatedAt = %v, want %v", response.CreatedAt, group.CreatedAt)
	}
	if response.UpdatedAt != group.UpdatedAt {
		t.Errorf("ToResponse() UpdatedAt = %v, want %v", response.UpdatedAt, group.UpdatedAt)
	}
}

func TestGroupRepository_Update_MonitoringEnabled(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()

	repo := NewGroupRepository(db)
	ctx := context.Background()

	// Create test group with monitoring enabled
	testGroup := &models.Group{
		UserID:            testutil.ID("user-1"),
		Name:              "Test Group",
		Color:             "#ff0000",
		Position:          0,
		IsDefault:         false,
		MonitoringEnabled: true,
		CreatedAt:         time.Now(),
		UpdatedAt:         time.Now(),
	}

	createGroups(t, repo, testGroup)

	// Update to disable monitoring
	testGroup.MonitoringEnabled = false
	testGroup.UpdatedAt = time.Now()

	err := repo.Update(ctx, testGroup)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	// Verify monitoring_enabled was updated
	updated, err := repo.GetByID(ctx, testGroup.ID)
	if err != nil {
		t.Fatalf("Failed to retrieve updated group: %v", err)
	}
	if updated.MonitoringEnabled != false {
		t.Errorf("Update() MonitoringEnabled = %v, want %v", updated.MonitoringEnabled, false)
	}

	// Update to re-enable monitoring
	testGroup.MonitoringEnabled = true
	testGroup.UpdatedAt = time.Now()

	err = repo.Update(ctx, testGroup)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	// Verify monitoring_enabled was updated back
	updated, err = repo.GetByID(ctx, testGroup.ID)
	if err != nil {
		t.Fatalf("Failed to retrieve updated group: %v", err)
	}
	if updated.MonitoringEnabled != true {
		t.Errorf("Update() MonitoringEnabled = %v, want %v", updated.MonitoringEnabled, true)
	}
}

func TestGroupRepository_DeleteWithServicesAlsoDeletesWidgets(t *testing.T) {
	db := setupGroupTestDB(t)
	defer db.Close()
	repo := NewGroupRepository(db)
	ctx := context.Background()

	user := testutil.ID("user-1")
	group := &models.Group{UserID: user, Name: "Media", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	createGroups(t, repo, group)
	for name, groupID := range map[string]*string{"s-in": &group.ID, "s-out": nil} {
		createServiceDirectly(t, db, &models.Service{ID: testutil.ID(name), UserID: user, Name: name, URL: "http://" + name + ".lan", GroupID: groupID, CreatedAt: time.Now(), UpdatedAt: time.Now()})
	}
	widgets := NewWidgetRepository(db)
	for name, groupID := range map[string]*string{"w-in": &group.ID, "w-out": nil} {
		widget := newTestWidget(user, "clock")
		widget.ID, widget.GroupID = testutil.ID(name), groupID
		if err := widgets.Create(ctx, widget, 10); err != nil {
			t.Fatalf("Failed to create widget: %v", err)
		}
	}

	if err := repo.Delete(ctx, group.ID, user, true); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	for table, want := range map[string]string{"services": testutil.ID("s-out"), "widgets": testutil.ID("w-out")} {
		var ids []string
		rows, err := db.Query(`SELECT id FROM ` + table)
		if err != nil {
			t.Fatalf("Failed to query %s: %v", table, err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("Failed to scan: %v", err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) != 1 || ids[0] != want {
			t.Errorf("%s left = %v, want only %s", table, ids, want)
		}
	}
}
