// Slack account binding (PRD 08): identities map a signed team+user pair to a
// PocketBase user, and link_nonces carry the one-time link a person completes
// behind our own login. Both store hashes, never the raw nonce.
package main

import (
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func (s *identityStore) userForSubject(provider, subject string) (*user, error) {
	record, err := s.app.FindFirstRecordByFilter(identitiesCollection,
		"provider={:provider} && subject={:subject}",
		dbx.Params{"provider": provider, "subject": subject})
	if err != nil {
		return nil, err
	}
	return s.userByID(record.GetString("user"))
}

// bindSubject writes or moves the mapping. The nonce gate lives above it.
func (s *identityStore) bindSubject(provider, subject, userID string) error {
	record, err := s.app.FindFirstRecordByFilter(identitiesCollection,
		"provider={:provider} && subject={:subject}",
		dbx.Params{"provider": provider, "subject": subject})
	if err != nil {
		collection, err := s.app.FindCollectionByNameOrId(identitiesCollection)
		if err != nil {
			return err
		}
		record = core.NewRecord(collection)
		record.Set("provider", provider)
		record.Set("subject", subject)
	}
	record.Set("user", userID)
	return s.app.Save(record)
}

// createLinkNonce returns the raw nonce once; only its hash is stored.
func (s *identityStore) createLinkNonce(provider, subject string, now time.Time) (string, error) {
	raw, err := randomToken()
	if err != nil {
		return "", err
	}
	collection, err := s.app.FindCollectionByNameOrId(noncesCollection)
	if err != nil {
		return "", err
	}
	record := core.NewRecord(collection)
	record.Set("provider", provider)
	record.Set("subject", subject)
	record.Set("nonce_sha256", tokenHash(raw))
	record.Set("expires_at", now.Add(nonceTTL))
	if err := s.app.Save(record); err != nil {
		return "", err
	}
	return raw, nil
}

// peekLinkNonce validates without consuming, for the confirmation page.
func (s *identityStore) peekLinkNonce(raw, provider string, now time.Time) (string, error) {
	record, err := s.app.FindFirstRecordByFilter(noncesCollection,
		"nonce_sha256={:hash} && provider={:provider}",
		dbx.Params{"hash": tokenHash(raw), "provider": provider})
	if err != nil {
		return "", errNonceInvalid
	}
	if !record.GetDateTime("used_at").IsZero() {
		return "", errNonceUsed
	}
	if !record.GetDateTime("expires_at").Time().After(now) {
		return "", errNonceExpired
	}
	return record.GetString("subject"), nil
}

// consumeLinkNonce burns the nonce once. Reuse and expiry both fail and write
// nothing; the caller binds the identity only after this returns.
func (s *identityStore) consumeLinkNonce(raw, provider string, now time.Time) (string, error) {
	var subject string
	err := s.app.RunInTransaction(func(tx core.App) error {
		record, err := tx.FindFirstRecordByFilter(noncesCollection,
			"nonce_sha256={:hash} && provider={:provider} && used_at=''",
			dbx.Params{"hash": tokenHash(raw), "provider": provider})
		if err != nil {
			return errNonceInvalid
		}
		if !record.GetDateTime("expires_at").Time().After(now) {
			return errNonceExpired
		}
		record.Set("used_at", now)
		if err := tx.Save(record); err != nil {
			return err
		}
		subject = record.GetString("subject")
		return nil
	})
	if err != nil {
		return "", err
	}
	return subject, nil
}
