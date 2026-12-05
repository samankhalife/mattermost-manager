package httpapi

import (
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/mattermost"
)

const (
	directoryFetchSize = 200
	directoryMaxUsers  = 10000
)

func (h handler) authorizedUsers(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.users.view")
}

func (h handler) manageUsers(r *http.Request) bool {
	return h.hasSectionPermission(r, "catalog.users.manage")
}

func directoryPage(c *gin.Context) (int, int, bool) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "page must be a positive integer"})
		return 0, 0, false
	}
	perPage, err := strconv.Atoi(c.DefaultQuery("per_page", "25"))
	if err != nil || perPage < 1 || perPage > 200 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "per_page must be between 1 and 200"})
		return 0, 0, false
	}
	return page, perPage, true
}

func (h handler) listMattermostDirectory(r *http.Request) ([]mattermost.User, error) {
	users := make([]mattermost.User, 0, directoryFetchSize)
	for upstreamPage := 0; len(users) < directoryMaxUsers; upstreamPage++ {
		batch, err := h.d.MM.ListUsers(r.Context(), upstreamPage, directoryFetchSize)
		if err != nil {
			return nil, err
		}
		remaining := directoryMaxUsers - len(users)
		if len(batch) > remaining {
			batch = batch[:remaining]
		}
		users = append(users, batch...)
		if len(batch) < directoryFetchSize {
			break
		}
	}
	return users, nil
}

func directoryUpstreamError(c *gin.Context, err error) {
	var apiErr *mattermost.APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost user directory access was denied"})
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost user directory is unavailable"})
}

func (h handler) mattermostDirectory(c *gin.Context, excludeAssigned bool) {
	if !h.authorizedUsers(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return
	}
	page, perPage, ok := directoryPage(c)
	if !ok {
		return
	}
	users, err := h.listMattermostDirectory(c.Request)
	if err != nil {
		directoryUpstreamError(c, err)
		return
	}

	assigned := map[string]bool{}
	if excludeAssigned && h.d.DB != nil {
		rows, queryErr := h.d.DB.QueryContext(c.Request.Context(), `SELECT mattermost_user_id FROM agents WHERE mattermost_user_id IS NOT NULL AND mattermost_user_id<>''`)
		if queryErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "agent directory is unavailable"})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"message": "agent directory is unavailable"})
				return
			}
			assigned[id] = true
		}
		if err := rows.Err(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"message": "agent directory is unavailable"})
			return
		}
	}

	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	items := make([]gin.H, 0, len(users))
	for _, user := range users {
		if user.IsBot || user.ID == "" {
			continue
		}
		if excludeAssigned && assigned[user.ID] {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(user.Username), search) && !strings.Contains(strings.ToLower(user.Email), search) {
			continue
		}
		items = append(items, gin.H{
			"mattermost_user_id": user.ID,
			"username":           user.Username,
			"email":              user.Email,
		})
	}

	total := len(items)
	totalPages := 0
	if total > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	start := (page - 1) * perPage
	if start > total {
		start = total
	}
	end := start + perPage
	if end > total {
		end = total
	}
	pagedItems := items[start:end]
	from, to := 0, 0
	if len(pagedItems) > 0 {
		from = start + 1
		to = end
	}

	c.JSON(http.StatusOK, gin.H{
		"data": pagedItems,
		"meta": gin.H{
			"page":        page,
			"per_page":    perPage,
			"count":       len(pagedItems),
			"total":       total,
			"total_pages": totalPages,
			"from":        from,
			"to":          to,
			"has_more":    page < totalPages,
		},
	})
}

func (h handler) listUsers(c *gin.Context) {
	h.mattermostDirectory(c, false)
}

func (h handler) listAgentCandidates(c *gin.Context) {
	h.mattermostDirectory(c, true)
}

type userCreateInput struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

type userBulkInput struct {
	Users []userCreateInput `json:"users"`
}

var mattermostUsernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func normalizeUserInput(input userCreateInput) userCreateInput {
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	input.FirstName = strings.TrimSpace(input.FirstName)
	input.LastName = strings.TrimSpace(input.LastName)
	return input
}

func validateUserInput(input userCreateInput) string {
	if !mattermostUsernamePattern.MatchString(input.Username) {
		return "username must contain only lowercase letters, numbers, dots, dashes, or underscores"
	}
	address, err := mail.ParseAddress(input.Email)
	if err != nil || !strings.EqualFold(address.Address, input.Email) {
		return "email must be valid"
	}
	if len(input.Password) < 8 {
		return "password must be at least 8 characters"
	}
	return ""
}

func userResult(user mattermost.User) gin.H {
	return gin.H{"mattermost_user_id": user.ID, "username": user.Username, "email": user.Email, "first_name": user.FirstName, "last_name": user.LastName}
}

func duplicateUserError(err error) bool {
	var apiErr *mattermost.APIError
	if !errors.As(err, &apiErr) || (apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusConflict) {
		return false
	}
	message := strings.ToLower(apiErr.Message + " " + apiErr.DetailedError + " " + apiErr.ID)
	return strings.Contains(message, "already") || strings.Contains(message, "taken") || strings.Contains(message, "exist") || strings.Contains(message, "duplicate")
}

func (h handler) userWriteAllowed(c *gin.Context) bool {
	if h.d.SideEffectFence || h.d.ShadowReadsOnly {
		c.JSON(http.StatusForbidden, gin.H{"message": "writes disabled by side-effect fence"})
		return false
	}
	if !h.manageUsers(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
		return false
	}
	if h.d.MM == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Mattermost integration is unavailable"})
		return false
	}
	return true
}

func (h handler) createUser(c *gin.Context) {
	if !h.userWriteAllowed(c) {
		return
	}
	var input userCreateInput
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "invalid user payload"})
		return
	}
	input = normalizeUserInput(input)
	if message := validateUserInput(input); message != "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": message})
		return
	}
	user, err := h.d.MM.CreateDirectoryUser(c.Request.Context(), mattermost.CreateUserInput{Username: input.Username, Email: input.Email, Password: input.Password, FirstName: input.FirstName, LastName: input.LastName})
	if duplicateUserError(err) {
		c.JSON(http.StatusConflict, gin.H{"message": "username or email already exists"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost user creation failed"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"message": "User created", "data": userResult(user)})
}

func (h handler) bulkCreateUsers(c *gin.Context) {
	if !h.userWriteAllowed(c) {
		return
	}
	var input userBulkInput
	if c.ShouldBindJSON(&input) != nil || len(input.Users) == 0 || len(input.Users) > 100 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "users must contain between 1 and 100 entries"})
		return
	}
	created, skipped, failed := 0, 0, 0
	results := make([]gin.H, 0, len(input.Users))
	seen := make(map[string]bool, len(input.Users)*2)
	for index, raw := range input.Users {
		item := normalizeUserInput(raw)
		result := gin.H{"index": index, "username": item.Username, "email": item.Email}
		if message := validateUserInput(item); message != "" {
			failed++
			result["status"] = "failed"
			result["message"] = message
			results = append(results, result)
			continue
		}
		usernameKey, emailKey := "username:"+item.Username, "email:"+item.Email
		if seen[usernameKey] || seen[emailKey] {
			skipped++
			result["status"] = "skipped"
			result["message"] = "duplicate username or email in request"
			results = append(results, result)
			continue
		}
		seen[usernameKey], seen[emailKey] = true, true
		user, err := h.d.MM.CreateDirectoryUser(c.Request.Context(), mattermost.CreateUserInput{Username: item.Username, Email: item.Email, Password: item.Password, FirstName: item.FirstName, LastName: item.LastName})
		if duplicateUserError(err) {
			skipped++
			result["status"] = "skipped"
			result["message"] = "username or email already exists"
		} else if err != nil {
			failed++
			result["status"] = "failed"
			result["message"] = "Mattermost user creation failed"
		} else {
			created++
			result["status"] = "created"
			result["mattermost_user_id"] = user.ID
		}
		results = append(results, result)
	}
	c.JSON(http.StatusOK, gin.H{"message": "Bulk user creation completed", "data": gin.H{"selected": len(input.Users), "created": created, "skipped": skipped, "failed": failed, "results": results}})
}

func (h handler) setUserPassword(c *gin.Context) {
	if !h.userWriteAllowed(c) {
		return
	}
	userID := strings.TrimSpace(c.Param("mattermostUserID"))
	var input struct {
		NewPassword string `json:"new_password"`
	}
	if userID == "" || c.ShouldBindJSON(&input) != nil || len(input.NewPassword) < 8 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "user id and a password of at least 8 characters are required"})
		return
	}
	if err := h.d.MM.SetUserPassword(c.Request.Context(), userID, input.NewPassword); err != nil {
		var apiErr *mattermost.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			c.JSON(http.StatusNotFound, gin.H{"message": "Mattermost user was not found"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost password update failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Mattermost password updated"})
}

func (h handler) setUserEmail(c *gin.Context) {
	if !h.userWriteAllowed(c) {
		return
	}
	userID := strings.TrimSpace(c.Param("mattermostUserID"))
	var input struct {
		Email string `json:"email"`
	}
	if userID == "" || c.ShouldBindJSON(&input) != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "user id and email are required"})
		return
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(input.Email)
	if err != nil || !strings.EqualFold(address.Address, input.Email) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"message": "email must be valid"})
		return
	}
	user, err := h.d.MM.SetUserEmail(c.Request.Context(), userID, input.Email)
	if duplicateUserError(err) {
		c.JSON(http.StatusConflict, gin.H{"message": "email already exists"})
		return
	}
	if err != nil {
		var apiErr *mattermost.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			c.JSON(http.StatusNotFound, gin.H{"message": "Mattermost user was not found"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"message": "Mattermost email update failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Mattermost email updated", "data": userResult(user)})
}
