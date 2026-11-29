package store

import (
	"context"
	"database/sql"
	"errors"
)

// MCPConnectionStatus is the stored state of an MCP connection.
type MCPConnectionStatus string

const (
	MCPConnectionApproved MCPConnectionStatus = "approved"
	MCPConnectionRevoked  MCPConnectionStatus = "revoked"
)

// MCPConnectionPermission bounds the methods available to a connection.
type MCPConnectionPermission string

const (
	MCPConnectionReadOnly  MCPConnectionPermission = "read_only"
	MCPConnectionReadWrite MCPConnectionPermission = "read_write"
)

// MCPConnection stores authorization state and the token hash for a client.
// Timestamps are Unix seconds. A zero ExpiresAt means there is no expiration.
type MCPConnection struct {
	ID          string                  `json:"id"`
	UserID      int32                   `json:"-"`
	Label       string                  `json:"label"`
	TokenHash   string                  `json:"-"`
	Status      MCPConnectionStatus     `json:"status"`
	CreatedAt   int64                   `json:"createdAt"`
	RequestedAt int64                   `json:"requestedAt"`
	ExpiresAt   int64                   `json:"expiresAt"`
	RemoteIP    string                  `json:"remoteIp"`
	Permission  MCPConnectionPermission `json:"permission"`
}

// CreateMCPConnection persists a connection without changing a previous record.
func (s *Store) CreateMCPConnection(ctx context.Context, connection *MCPConnection, proof *UserSecurityProof) error {
	if connection.Permission == "" {
		connection.Permission = MCPConnectionReadWrite
	}
	if connection.Permission != MCPConnectionReadWrite && connection.Permission != MCPConnectionReadOnly {
		return errors.New("invalid MCP connection permission")
	}
	return s.runSerializable(ctx, func(tx *sql.Tx) error {
		if proof != nil && proof.UserID != connection.UserID {
			return ErrUserTwoFactorChanged
		}
		if err := s.checkUserSecurityProof(ctx, tx, proof, connection.UserID); err != nil {
			return err
		}
		return s.driver.CreateMCPConnectionTx(ctx, tx, connection)
	})
}

// ListMCPConnections returns one user's connections, newest first.
func (s *Store) ListMCPConnections(ctx context.Context, userID int32) ([]*MCPConnection, error) {
	return s.driver.ListMCPConnections(ctx, userID)
}

// GetMCPConnectionByHash reads the connection and its owner's current status
// in one query. If there is no match, it returns a nil connection and empty status.
func (s *Store) GetMCPConnectionByHash(ctx context.Context, tokenHash string) (*MCPConnection, RowStatus, error) {
	return s.driver.GetMCPConnectionByHash(ctx, tokenHash)
}

// RecordMCPConnectionFirstUse records the first request's time and IP for an
// approved connection. Later requests preserve those values.
func (s *Store) RecordMCPConnectionFirstUse(ctx context.Context, tokenHash string, requestedAt int64, remoteIP string) error {
	return s.driver.RecordMCPConnectionFirstUse(ctx, tokenHash, requestedAt, remoteIP)
}

// UpdateMCPConnection changes the status and expiry only when the specified
// connection belongs to the user and its state matches from. It reports whether
// the row changed.
func (s *Store) UpdateMCPConnection(ctx context.Context, userID int32, id string, from MCPConnectionStatus, to MCPConnectionStatus, expiresAt int64) (bool, error) {
	return s.driver.UpdateMCPConnection(ctx, userID, id, from, to, expiresAt)
}

// DeleteMCPConnection permanently removes the connection owned by userID and
// reports whether a row was deleted.
func (s *Store) DeleteMCPConnection(ctx context.Context, userID int32, id string) (bool, error) {
	return s.driver.DeleteMCPConnection(ctx, userID, id)
}
