package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cobble/internal/blackboard"
	"cobble/internal/secretstore"
)

// Secret verbs expose the core secret store to the control plane. Only
// `secret-get` ever prints a value; every other verb returns metadata, hints and
// health so a BFF log, audit row or error response can never carry a credential.

// runSecretCommand dispatches one `cobble secret-*` verb.
func runSecretCommand(fs *flag.FlagSet, bb *blackboard.Blackboard, runtimeDir string) error {
	verb := fs.Arg(0)
	sub := flag.NewFlagSet("cobble "+verb, flag.ContinueOnError)
	name := sub.String("name", "", "secret name, e.g. platform.api_key")
	value := sub.String("value", "", "secret value (prefer --value-file)")
	valueFile := sub.String("value-file", "", "read the secret value from a file")
	hint := sub.String("hint", "", "non-secret hint shown beside the reference")
	scope := sub.String("scope", "platform", "platform|mcp|model|other")
	version := sub.Int64("version", 0, "secret version (secret-rollback)")
	ownerKind := sub.String("owner-kind", "", "reference owner kind (secret-reference)")
	ownerID := sub.String("owner-id", "", "reference owner id (secret-reference)")
	action := sub.String("action", "list", "list|add|remove (secret-reference)")
	force := sub.Bool("force", false, "delete even when the secret is referenced")
	keyFile := sub.String("master-key-file", filepath.Join(runtimeDir, "data", "master.key"),
		"master key file (0600); COBBLE_MASTER_KEY overrides it")
	if err := sub.Parse(fs.Args()[1:]); err != nil {
		return err
	}

	keyPath := envOr("COBBLE_MASTER_KEY_FILE", *keyFile)
	key, err := secretstore.LoadOrCreateMasterKey(os.Getenv("COBBLE_MASTER_KEY"), keyPath)
	if err != nil {
		return err
	}
	defer key.Zero()
	store := secretstore.New(bb, key)

	switch verb {
	case "secret-set", "secret-rotate":
		secret, err := resolveSecretValue(*value, *valueFile)
		if err != nil {
			return err
		}
		var record blackboard.SecretRecord
		if verb == "secret-set" {
			record, err = store.Set(*name, secret, *hint, *scope)
		} else {
			record, err = store.Rotate(*name, secret, *hint)
		}
		if err != nil {
			return err
		}
		return printJSON(secretMetadata(record, ""))

	case "secret-get":
		secret, record, err := store.Get(*name)
		if err != nil {
			return err
		}
		payload := secretMetadata(record, "ok")
		payload["value"] = string(secret)
		return printJSON(payload)

	case "secret-list":
		records, err := store.List()
		if err != nil {
			return err
		}
		items := make([]map[string]any, 0, len(records))
		for _, record := range records {
			health := "ok"
			if err := store.Check(record.Name); err != nil {
				health = "unreadable"
			}
			items = append(items, secretMetadata(record, health))
		}
		return printJSON(map[string]any{
			"key_fingerprint": store.Fingerprint(), "secrets": items,
		})

	case "secret-check":
		health, err := store.AllChecks()
		if err != nil {
			return err
		}
		return printJSON(map[string]any{
			"key_fingerprint": store.Fingerprint(), "health": health,
		})

	case "secret-rollback":
		record, err := store.Rollback(*name, *version)
		if err != nil {
			return err
		}
		return printJSON(secretMetadata(record, ""))

	case "secret-delete":
		if err := store.Delete(*name, *force); err != nil {
			return err
		}
		return printJSON(map[string]any{"deleted": *name})

	case "secret-reference":
		return runSecretReference(store, *action, *name, *ownerKind, *ownerID)

	default:
		return fmt.Errorf("%w: unknown secret verb %q", secretstore.ErrInvalidInput, verb)
	}
}

func runSecretReference(
	store *secretstore.Store,
	action, name, ownerKind, ownerID string,
) error {
	switch action {
	case "add":
		if err := store.AddReference(name, ownerKind, ownerID); err != nil {
			return err
		}
		return printJSON(map[string]any{"name": name, "owner": ownerKind + ":" + ownerID})
	case "remove":
		if err := store.RemoveReference(name, ownerKind, ownerID); err != nil {
			return err
		}
		return printJSON(map[string]any{"removed": ownerKind + ":" + ownerID, "name": name})
	case "list":
		references, err := store.References(name)
		if err != nil {
			return err
		}
		owners := make([]string, 0, len(references))
		for _, reference := range references {
			owners = append(owners, reference.OwnerKind+":"+reference.OwnerID)
		}
		return printJSON(map[string]any{"name": name, "referenced_by": owners})
	default:
		return fmt.Errorf("%w: unknown reference action %q", secretstore.ErrInvalidInput, action)
	}
}

// resolveSecretValue reads the value from a file when one is given, so the value
// stays out of the process table and shell history.
func resolveSecretValue(value, valueFile string) (string, error) {
	if strings.TrimSpace(valueFile) != "" {
		raw, err := os.ReadFile(valueFile)
		if err != nil {
			return "", fmt.Errorf("read secret value file: %w", err)
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	if value == "" {
		return "", fmt.Errorf("%w: pass --value or --value-file", secretstore.ErrInvalidInput)
	}
	return value, nil
}

// secretMetadata renders the control-plane-visible fields. It never includes a
// value, a nonce or a ciphertext.
func secretMetadata(record blackboard.SecretRecord, health string) map[string]any {
	payload := map[string]any{
		"name":            record.Name,
		"hint":            record.Hint,
		"scope":           record.Scope,
		"status":          record.Status,
		"current_version": record.CurrentVersion,
		"key_fingerprint": record.KeyFingerprint,
		"created_at":      record.CreatedAt,
		"updated_at":      record.UpdatedAt,
	}
	if health != "" {
		payload["health"] = health
	}
	return payload
}

// writeSecretError renders one machine-readable error envelope. Messages never
// contain the secret value: the store only echoes names, versions and owners.
func writeSecretError(err error) {
	code := "secret_error"
	switch {
	case errors.Is(err, secretstore.ErrUnknownSecret):
		code = "unknown_secret"
	case errors.Is(err, secretstore.ErrSecretReferenced):
		code = "secret_referenced"
	case errors.Is(err, secretstore.ErrNoMasterKey),
		errors.Is(err, secretstore.ErrKeyPermissions),
		errors.Is(err, secretstore.ErrKeyMalformed):
		code = "master_key_invalid"
	case errors.Is(err, secretstore.ErrUnreadable):
		code = "secret_unreadable"
	case errors.Is(err, secretstore.ErrInvalidInput):
		code = "invalid_input"
	}
	envelope := map[string]any{"error": map[string]string{"code": code, "message": err.Error()}}
	encoder := json.NewEncoder(os.Stderr)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(envelope)
}
