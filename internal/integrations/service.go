package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Service struct {
	DB        *sql.DB
	Encryptor *Encryptor
	Now       func() time.Time
}

func New(db *sql.DB, encryptor *Encryptor) (*Service, error) {
	if db == nil {
		return nil, errors.New("integrations require a database")
	}
	if encryptor == nil {
		return nil, errors.New("integrations require credential encryption")
	}
	return &Service{DB: db, Encryptor: encryptor, Now: time.Now}, nil
}

func (s *Service) Create(ctx context.Context, input CreateInput) (Integration, error) {
	if err := ValidateCreate(&input); err != nil {
		return Integration{}, err
	}
	var value Integration
	var publicURL sql.NullString
	var configuration []byte
	err := s.DB.QueryRowContext(ctx, `INSERT INTO external_integrations(name,provider,base_url,public_url,enabled,status,configuration,created_by,updated_by,created_at,updated_at) VALUES($1,$2,$3,NULLIF($4,''),$5,'unknown',$6,$7,$7,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP) RETURNING id,name,provider,base_url,public_url,enabled,status,configuration,created_by,updated_by,created_at,updated_at`, input.Name, input.Provider, input.BaseURL, input.PublicURL, input.Enabled, []byte(input.Configuration), input.ActorID).Scan(&value.ID, &value.Name, &value.Provider, &value.BaseURL, &publicURL, &value.Enabled, &value.Status, &configuration, &value.CreatedBy, &value.UpdatedBy, &value.CreatedAt, &value.UpdatedAt)
	if err != nil {
		return Integration{}, fmt.Errorf("create integration: %w", err)
	}
	value.PublicURL = publicURL.String
	value.Configuration = json.RawMessage(configuration)
	return value, nil
}

func (s *Service) Get(ctx context.Context, id int64) (Integration, error) {
	if id < 1 {
		return Integration{}, errors.New("integration ID is required")
	}
	value, err := s.scanIntegration(s.DB.QueryRowContext(ctx, `SELECT id,name,provider,base_url,public_url,enabled,status,configuration,last_tested_at,last_success_at,last_error_code,last_error_message,created_by,updated_by,created_at,updated_at FROM external_integrations WHERE id=$1 AND deleted_at IS NULL`, id))
	if err != nil {
		return Integration{}, err
	}
	credentials, err := s.listCredentialDTOs(ctx, id)
	if err != nil {
		return Integration{}, err
	}
	value.Credentials = credentials
	return value, nil
}

func (s *Service) List(ctx context.Context) ([]Integration, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,name,provider,base_url,public_url,enabled,status,configuration,last_tested_at,last_success_at,last_error_code,last_error_message,created_by,updated_by,created_at,updated_at FROM external_integrations WHERE deleted_at IS NULL ORDER BY name,id`)
	if err != nil {
		return nil, fmt.Errorf("list integrations: %w", err)
	}
	defer rows.Close()
	var result []Integration
	for rows.Next() {
		value, err := scanIntegrationRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Service) Update(ctx context.Context, id int64, input UpdateInput) (Integration, error) {
	if id < 1 {
		return Integration{}, errors.New("integration ID is required")
	}
	if err := ValidateUpdate(&input); err != nil {
		return Integration{}, err
	}
	var value Integration
	var publicURL sql.NullString
	var configuration []byte
	err := s.DB.QueryRowContext(ctx, `UPDATE external_integrations SET name=$1,base_url=$2,public_url=NULLIF($3,''),enabled=$4,configuration=$5,updated_by=$6,updated_at=CURRENT_TIMESTAMP WHERE id=$7 AND deleted_at IS NULL RETURNING id,name,provider,base_url,public_url,enabled,status,configuration,created_by,updated_by,created_at,updated_at`, input.Name, input.BaseURL, input.PublicURL, input.Enabled, []byte(input.Configuration), input.ActorID, id).Scan(&value.ID, &value.Name, &value.Provider, &value.BaseURL, &publicURL, &value.Enabled, &value.Status, &configuration, &value.CreatedBy, &value.UpdatedBy, &value.CreatedAt, &value.UpdatedAt)
	if err != nil {
		return Integration{}, fmt.Errorf("update integration: %w", err)
	}
	value.PublicURL = publicURL.String
	value.Configuration = json.RawMessage(configuration)
	return value, nil
}

func (s *Service) Delete(ctx context.Context, id, actorID int64) error {
	if id < 1 || actorID < 1 {
		return errors.New("integration and actor are required")
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE external_integrations SET enabled=FALSE,deleted_at=CURRENT_TIMESTAMP,updated_by=$2,updated_at=CURRENT_TIMESTAMP WHERE id=$1 AND deleted_at IS NULL`, id, actorID)
	if err != nil {
		return fmt.Errorf("delete integration: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Service) SetCredential(ctx context.Context, integrationID, actorID int64, provider Provider, typ CredentialType, secret string) (CredentialDTO, error) {
	if integrationID < 1 || actorID < 1 {
		return CredentialDTO{}, errors.New("integration and actor are required")
	}
	if !typ.ValidFor(provider) {
		return CredentialDTO{}, errors.New("credential type is invalid for provider")
	}
	encrypted, err := s.Encryptor.Encrypt(secret, credentialAAD(integrationID, typ))
	if err != nil {
		return CredentialDTO{}, err
	}
	var rotated time.Time
	err = s.DB.QueryRowContext(ctx, `INSERT INTO integration_credentials(integration_id,credential_type,ciphertext,nonce,key_version,credential_hint,rotated_at,updated_by) VALUES($1,$2,$3,$4,$5,$6,CURRENT_TIMESTAMP,$7) ON CONFLICT(integration_id,credential_type) DO UPDATE SET ciphertext=EXCLUDED.ciphertext,nonce=EXCLUDED.nonce,key_version=EXCLUDED.key_version,credential_hint=EXCLUDED.credential_hint,rotated_at=CURRENT_TIMESTAMP,updated_by=EXCLUDED.updated_by RETURNING rotated_at`, integrationID, typ, encrypted.Ciphertext, encrypted.Nonce, encrypted.KeyVersion, encrypted.Hint, actorID).Scan(&rotated)
	if err != nil {
		return CredentialDTO{}, fmt.Errorf("store integration credential: %w", err)
	}
	return CredentialDTO{Type: typ, Configured: true, Hint: encrypted.Hint, KeyVersion: encrypted.KeyVersion, RotatedAt: &rotated, UpdatedBy: actorID}, nil
}

func (s *Service) Credential(ctx context.Context, integrationID int64, typ CredentialType) (string, error) {
	var encrypted EncryptedCredential
	err := s.DB.QueryRowContext(ctx, `SELECT ciphertext,nonce,key_version,credential_hint FROM integration_credentials WHERE integration_id=$1 AND credential_type=$2`, integrationID, typ).Scan(&encrypted.Ciphertext, &encrypted.Nonce, &encrypted.KeyVersion, &encrypted.Hint)
	if err != nil {
		return "", err
	}
	return s.Encryptor.Decrypt(encrypted, credentialAAD(integrationID, typ))
}

func (s *Service) RemoveCredential(ctx context.Context, integrationID, actorID int64, typ CredentialType) error {
	if integrationID < 1 || actorID < 1 {
		return errors.New("integration and actor are required")
	}
	result, err := s.DB.ExecContext(ctx, `DELETE FROM integration_credentials WHERE integration_id=$1 AND credential_type=$2`, integrationID, typ)
	if err != nil {
		return fmt.Errorf("remove integration credential: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Service) scanIntegration(row rowScanner) (Integration, error) {
	return scanIntegrationRow(row)
}

func scanIntegrationRow(row rowScanner) (Integration, error) {
	var value Integration
	var publicURL, errorCode, errorMessage sql.NullString
	var lastTested, lastSuccess sql.NullTime
	var configuration []byte
	err := row.Scan(&value.ID, &value.Name, &value.Provider, &value.BaseURL, &publicURL, &value.Enabled, &value.Status, &configuration, &lastTested, &lastSuccess, &errorCode, &errorMessage, &value.CreatedBy, &value.UpdatedBy, &value.CreatedAt, &value.UpdatedAt)
	if err != nil {
		return Integration{}, err
	}
	value.PublicURL = publicURL.String
	value.Configuration = json.RawMessage(configuration)
	value.LastErrorCode = errorCode.String
	value.LastErrorMessage = errorMessage.String
	if lastTested.Valid {
		value.LastTestedAt = &lastTested.Time
	}
	if lastSuccess.Valid {
		value.LastSuccessAt = &lastSuccess.Time
	}
	return value, nil
}

func (s *Service) listCredentialDTOs(ctx context.Context, integrationID int64) ([]CredentialDTO, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT credential_type,credential_hint,key_version,rotated_at,updated_by FROM integration_credentials WHERE integration_id=$1 ORDER BY credential_type`, integrationID)
	if err != nil {
		return nil, fmt.Errorf("list integration credentials: %w", err)
	}
	defer rows.Close()
	var result []CredentialDTO
	for rows.Next() {
		var item CredentialDTO
		var rotated sql.NullTime
		if err := rows.Scan(&item.Type, &item.Hint, &item.KeyVersion, &rotated, &item.UpdatedBy); err != nil {
			return nil, err
		}
		item.Configured = true
		if rotated.Valid {
			item.RotatedAt = &rotated.Time
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
