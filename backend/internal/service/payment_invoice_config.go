package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyPaymentInvoiceConfig = "payment_invoice_config"
	InvoiceTypeNormal              = "normal"
	InvoiceTypeSpecial             = "special"
	InvoiceStorageReuseBackupS3    = "reuse_backup_s3"
	InvoiceStorageReuseImageS3     = "reuse_image_s3"
	InvoiceStorageCustom           = "custom"
	maxInvoiceTaxTiers             = 20
	maxInvoiceNoticeRunes          = 10000
	maxInvoiceFileRetentionDays    = 3650
)

type InvoiceTaxTier struct {
	MinAmount      float64 `json:"min_amount"`
	TaxRatePercent float64 `json:"tax_rate_percent"`
}

type PaymentInvoiceConfig struct {
	Enabled                   bool             `json:"enabled"`
	NormalEnabled             bool             `json:"normal_enabled"`
	NormalTaxTiers            []InvoiceTaxTier `json:"normal_tax_tiers"`
	SpecialEnabled            bool             `json:"special_enabled"`
	SpecialTaxTiers           []InvoiceTaxTier `json:"special_tax_tiers"`
	BonusKeepPercent          float64          `json:"bonus_keep_percent"`
	ChannelInstanceIDs        []string         `json:"channel_instance_ids"`
	ExclusiveChannels         bool             `json:"exclusive_channels"`
	MaxOrdersPerApplication   int              `json:"max_orders_per_application"`
	NoticeMarkdown            string           `json:"notice_markdown"`
	StorageSource             string           `json:"storage_source"`
	StorageBucket             string           `json:"storage_bucket"`
	StoragePrefix             string           `json:"storage_prefix"`
	StorageEndpoint           string           `json:"storage_endpoint"`
	Region                    string           `json:"region"`
	AccessKeyID               string           `json:"access_key_id,omitempty"`
	SecretAccessKey           string           `json:"secret_access_key,omitempty"` //nolint:revive // AWS field name
	ForcePathStyle            bool             `json:"force_path_style"`
	FileRetentionDays         int              `json:"file_retention_days"`
	AccessKeyIDConfigured     bool             `json:"access_key_id_configured,omitempty"`
	SecretAccessKeyConfigured bool             `json:"secret_access_key_configured,omitempty"`
}

type PaymentInvoiceConfigService struct {
	repo                    SettingRepository
	encryptor               SecretEncryptor
	client                  *dbent.Client
	providerEncryptionKey   payment.EncryptionKey
	encryptionKeyConfigured bool
	updateMu                sync.Mutex
}

type InvoicePublicConfig struct {
	Enabled                 bool   `json:"enabled"`
	NormalEnabled           bool   `json:"normal_enabled"`
	SpecialEnabled          bool   `json:"special_enabled"`
	MaxOrdersPerApplication int    `json:"max_orders_per_application"`
	NoticeMarkdown          string `json:"notice_markdown"`
}

func NewPaymentInvoiceConfigService(repo SettingRepository, encryptor SecretEncryptor, client *dbent.Client) *PaymentInvoiceConfigService {
	return &PaymentInvoiceConfigService{repo: repo, encryptor: encryptor, client: client, encryptionKeyConfigured: encryptor != nil}
}

func ProvidePaymentInvoiceConfigService(repo SettingRepository, encryptor SecretEncryptor, client *dbent.Client, key payment.EncryptionKey, cfg *config.Config) *PaymentInvoiceConfigService {
	service := NewPaymentInvoiceConfigService(repo, encryptor, client)
	service.encryptionKeyConfigured = cfg.Totp.EncryptionKeyConfigured
	service.providerEncryptionKey = key
	return service
}

func DefaultPaymentInvoiceConfig() PaymentInvoiceConfig {
	return PaymentInvoiceConfig{
		NormalTaxTiers:          []InvoiceTaxTier{},
		SpecialTaxTiers:         []InvoiceTaxTier{},
		ChannelInstanceIDs:      []string{},
		ExclusiveChannels:       true,
		MaxOrdersPerApplication: 50,
		StorageSource:           InvoiceStorageReuseBackupS3,
		StoragePrefix:           "invoices/",
		FileRetentionDays:       30,
	}
}

func (s *PaymentInvoiceConfigService) readConfigValue(ctx context.Context) (*string, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	raw, err := s.repo.GetValue(ctx, SettingKeyPaymentInvoiceConfig)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read payment invoice config: %w", err)
	}
	return &raw, nil
}

// Storage credentials remain encrypted here. Validate the business and storage
// sections independently so a bad delivery setting cannot disable payments.
func decodeStoredInvoiceConfig(raw *string) (PaymentInvoiceConfig, error) {
	cfg := DefaultPaymentInvoiceConfig()
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return cfg, nil
	}
	err := json.Unmarshal([]byte(*raw), &cfg)
	return cfg, err
}

func parseStoredInvoiceConfig(raw *string) PaymentInvoiceConfig {
	defaults := DefaultPaymentInvoiceConfig()
	cfg, err := decodeStoredInvoiceConfig(raw)
	if err != nil {
		slog.Warn("invalid payment invoice settings JSON; using defaults", "error", err)
		return defaults
	}
	if err := normalizeInvoiceBusinessConfig(&cfg); err != nil {
		slog.Warn("invalid saved invoice business settings; disabling invoice routing", "field", infraerrors.FromError(err).Metadata["field"])
		cfg = mergeInvoiceBusinessConfig(cfg, defaults)
	}
	if err := normalizeInvoiceStorageConfig(&cfg); err != nil {
		slog.Warn("invalid saved invoice storage settings; using defaults", "field", infraerrors.FromError(err).Metadata["field"])
		// Older builds accepted arbitrarily large retention values. Keep the
		// same storage target and existing credentials when clamping them.
		cfg.FileRetentionDays = max(0, min(cfg.FileRetentionDays, maxInvoiceFileRetentionDays))
		if err := normalizeInvoiceStorageConfig(&cfg); err != nil {
			cfg = mergeInvoiceStorageConfig(cfg, defaults)
		}
	}
	return cfg
}

func (s *PaymentInvoiceConfigService) load(ctx context.Context) (PaymentInvoiceConfig, error) {
	raw, err := s.readConfigValue(ctx)
	if err != nil {
		return PaymentInvoiceConfig{}, err
	}
	return parseStoredInvoiceConfig(raw), nil
}

func (s *PaymentInvoiceConfigService) loadForCheckout(ctx context.Context) PaymentInvoiceConfig {
	cfg, err := s.load(ctx)
	if err != nil {
		slog.Warn("payment invoice settings unavailable; disabling invoice routing", "error", err)
		return DefaultPaymentInvoiceConfig()
	}
	return cfg
}

func (s *PaymentInvoiceConfigService) GetPublicConfig(ctx context.Context) InvoicePublicConfig {
	return s.loadForCheckout(ctx).publicConfig()
}

func (cfg PaymentInvoiceConfig) publicConfig() InvoicePublicConfig {
	return InvoicePublicConfig{
		Enabled: cfg.Enabled, NormalEnabled: cfg.NormalEnabled, SpecialEnabled: cfg.SpecialEnabled,
		MaxOrdersPerApplication: cfg.MaxOrdersPerApplication, NoticeMarkdown: cfg.NoticeMarkdown,
	}

}

func (s *PaymentInvoiceConfigService) GetConfig(ctx context.Context) (PaymentInvoiceConfig, error) {
	return s.GetStorageConfigForSource(ctx, "")
}

func (s *PaymentInvoiceConfigService) GetStorageConfigForSource(ctx context.Context, source string) (PaymentInvoiceConfig, error) {
	cfg, err := s.load(ctx)
	if err != nil {
		return cfg, err
	}
	if source != "" {
		cfg.StorageSource = source
	}
	if err := normalizeInvoiceStorageConfig(&cfg); err != nil {
		return PaymentInvoiceConfig{}, err
	}
	return s.decryptStorageConfig(cfg)
}

func (s *PaymentInvoiceConfigService) decryptStorageConfig(cfg PaymentInvoiceConfig) (PaymentInvoiceConfig, error) {
	if cfg.StorageSource != InvoiceStorageCustom {
		cfg.StorageEndpoint, cfg.Region, cfg.AccessKeyID, cfg.SecretAccessKey = "", "", "", ""
		cfg.ForcePathStyle = false
		return cfg, nil
	}
	var err error
	if cfg.AccessKeyID, err = s.invoiceCredential(cfg.AccessKeyID, false); err != nil {
		return PaymentInvoiceConfig{}, err
	}
	if cfg.SecretAccessKey, err = s.invoiceCredential(cfg.SecretAccessKey, false); err != nil {
		return PaymentInvoiceConfig{}, err
	}
	return cfg, nil
}

func (s *PaymentInvoiceConfigService) GetAdminConfig(ctx context.Context) (PaymentInvoiceConfig, error) {
	cfg, err := s.load(ctx)
	return cfg.redactCredentials(), err
}

func (cfg PaymentInvoiceConfig) redactCredentials() PaymentInvoiceConfig {
	cfg.AccessKeyIDConfigured = cfg.AccessKeyID != ""
	cfg.SecretAccessKeyConfigured = cfg.SecretAccessKey != ""
	cfg.AccessKeyID, cfg.SecretAccessKey = "", ""
	return cfg
}

func (s *PaymentInvoiceConfigService) UpdateBusinessConfig(ctx context.Context, input PaymentInvoiceConfig) (PaymentInvoiceConfig, error) {
	if err := normalizeInvoiceBusinessConfig(&input); err != nil {
		return PaymentInvoiceConfig{}, err
	}
	if input.Enabled {
		if err := s.validateChannelIDs(ctx, input.ChannelInstanceIDs); err != nil {
			return PaymentInvoiceConfig{}, err
		}
	}
	return s.saveMergedConfig(ctx, func(previous PaymentInvoiceConfig) PaymentInvoiceConfig {
		return mergeInvoiceBusinessConfig(previous, input)
	})
}

func (s *PaymentInvoiceConfigService) UpdateStorageConfig(ctx context.Context, input PaymentInvoiceConfig) (PaymentInvoiceConfig, error) {
	if err := normalizeInvoiceStorageConfig(&input); err != nil {
		return PaymentInvoiceConfig{}, err
	}
	if input.StorageSource == InvoiceStorageCustom {
		if (input.AccessKeyID != "" || input.SecretAccessKey != "") && !s.encryptionKeyConfigured {
			return PaymentInvoiceConfig{}, ErrSecretEncryptionKeyNotConfigured
		}
		var err error
		if input.AccessKeyID, err = s.invoiceCredential(input.AccessKeyID, true); err != nil {
			return PaymentInvoiceConfig{}, err
		}
		if input.SecretAccessKey, err = s.invoiceCredential(input.SecretAccessKey, true); err != nil {
			return PaymentInvoiceConfig{}, err
		}
	}
	return s.saveMergedConfig(ctx, func(previous PaymentInvoiceConfig) PaymentInvoiceConfig {
		cfg := mergeInvoiceStorageConfig(previous, input)
		if cfg.StorageSource != InvoiceStorageCustom {
			cfg.StorageEndpoint, cfg.Region, cfg.ForcePathStyle = previous.StorageEndpoint, previous.Region, previous.ForcePathStyle
			cfg.AccessKeyID, cfg.SecretAccessKey = previous.AccessKeyID, previous.SecretAccessKey
		} else {
			if cfg.AccessKeyID == "" {
				cfg.AccessKeyID = previous.AccessKeyID
			}
			if cfg.SecretAccessKey == "" {
				cfg.SecretAccessKey = previous.SecretAccessKey
			}
		}
		return cfg
	})
}

func mergeInvoiceBusinessConfig(old, in PaymentInvoiceConfig) PaymentInvoiceConfig {
	old.Enabled, old.NormalEnabled, old.SpecialEnabled = in.Enabled, in.NormalEnabled, in.SpecialEnabled
	old.NormalTaxTiers, old.SpecialTaxTiers, old.BonusKeepPercent = in.NormalTaxTiers, in.SpecialTaxTiers, in.BonusKeepPercent
	old.ChannelInstanceIDs, old.ExclusiveChannels = in.ChannelInstanceIDs, in.ExclusiveChannels
	old.MaxOrdersPerApplication, old.NoticeMarkdown = in.MaxOrdersPerApplication, in.NoticeMarkdown
	return old

}

func mergeInvoiceStorageConfig(old, in PaymentInvoiceConfig) PaymentInvoiceConfig {
	old.StorageSource, old.StorageBucket, old.StoragePrefix = in.StorageSource, in.StorageBucket, in.StoragePrefix
	old.StorageEndpoint, old.Region, old.ForcePathStyle = in.StorageEndpoint, in.Region, in.ForcePathStyle
	old.AccessKeyID, old.SecretAccessKey, old.FileRetentionDays = in.AccessKeyID, in.SecretAccessKey, in.FileRetentionDays
	return old
}

func (s *PaymentInvoiceConfigService) saveMergedConfig(ctx context.Context, merge func(PaymentInvoiceConfig) PaymentInvoiceConfig) (PaymentInvoiceConfig, error) {
	writer, supportsCAS := s.repo.(interface {
		CompareAndSwapPaymentInvoiceConfig(context.Context, *string, string) (bool, error)
	})
	if !supportsCAS {
		s.updateMu.Lock()
		defer s.updateMu.Unlock()
	}
	for range 3 {
		raw, err := s.readConfigValue(ctx)
		if err != nil {
			return PaymentInvoiceConfig{}, err
		}
		previous, err := decodeStoredInvoiceConfig(raw)
		if err != nil {
			var invalidType *json.UnmarshalTypeError
			if !errors.As(err, &invalidType) {
				previous = DefaultPaymentInvoiceConfig()
			}
		}
		cfg := merge(previous)
		cfg.AccessKeyIDConfigured, cfg.SecretAccessKeyConfigured = false, false
		data, err := json.Marshal(cfg)
		if err != nil {
			return PaymentInvoiceConfig{}, fmt.Errorf("encode payment invoice config: %w", err)
		}
		if !supportsCAS {
			err = s.repo.Set(ctx, SettingKeyPaymentInvoiceConfig, string(data))
			return cfg.redactCredentials(), err
		}
		saved, err := writer.CompareAndSwapPaymentInvoiceConfig(ctx, raw, string(data))
		if err != nil {
			return PaymentInvoiceConfig{}, fmt.Errorf("save payment invoice config: %w", err)
		}
		if saved {
			return cfg.redactCredentials(), nil
		}
	}
	return PaymentInvoiceConfig{}, infraerrors.Conflict("INVOICE_CONFIG_CONFLICT", "invoice config changed concurrently; retry the update")
}

// ResolveStorageConfig fills omitted custom credentials from the saved settings
// for a connection test. It neither persists settings nor changes production routing.
func (s *PaymentInvoiceConfigService) ResolveStorageConfig(ctx context.Context, cfg PaymentInvoiceConfig) (PaymentInvoiceConfig, error) {
	if err := normalizeInvoiceStorageConfig(&cfg); err != nil || cfg.StorageSource != InvoiceStorageCustom {
		return cfg, err
	}
	if cfg.AccessKeyID != "" && cfg.SecretAccessKey != "" {
		return cfg, nil
	}
	old, err := s.load(ctx)
	if err != nil {
		return PaymentInvoiceConfig{}, err
	}
	if cfg.AccessKeyID == "" {
		if cfg.AccessKeyID, err = s.invoiceCredential(old.AccessKeyID, false); err != nil {
			return PaymentInvoiceConfig{}, err
		}
	}
	if cfg.SecretAccessKey == "" {
		if cfg.SecretAccessKey, err = s.invoiceCredential(old.SecretAccessKey, false); err != nil {
			return PaymentInvoiceConfig{}, err
		}
	}
	return cfg, nil
}

func (s *PaymentInvoiceConfigService) invoiceCredential(value string, encrypt bool) (string, error) {
	if value == "" {
		return "", nil
	}
	if s.encryptor == nil {
		return "", fmt.Errorf("invoice storage encryption is not configured")
	}
	if encrypt {
		out, err := s.encryptor.Encrypt(value)
		if err != nil {
			return "", fmt.Errorf("encrypt invoice storage credential: %w", err)
		}
		return out, nil
	}
	out, err := s.encryptor.Decrypt(value)
	if err != nil {
		return "", fmt.Errorf("decrypt invoice storage credential: %w", err)
	}
	return out, nil
}

func normalizeInvoiceBusinessConfig(cfg *PaymentInvoiceConfig) error {
	var err error
	if cfg.NormalTaxTiers, err = normalizeInvoiceTaxTiers(cfg.NormalTaxTiers, cfg.NormalEnabled); err != nil {
		return invalidInvoiceConfig("normal_tax_tiers", err.Error())
	}
	if cfg.SpecialTaxTiers, err = normalizeInvoiceTaxTiers(cfg.SpecialTaxTiers, cfg.SpecialEnabled); err != nil {
		return invalidInvoiceConfig("special_tax_tiers", err.Error())
	}
	if math.IsNaN(cfg.BonusKeepPercent) || cfg.BonusKeepPercent < 0 || cfg.BonusKeepPercent > 100 {
		return invalidInvoiceConfig("bonus_keep_percent", "bonus retention must be between 0 and 100 percent")
	}
	if cfg.MaxOrdersPerApplication < 1 || cfg.MaxOrdersPerApplication > 200 {
		return invalidInvoiceConfig("max_orders_per_application", "maximum invoice orders must be between 1 and 200")
	}
	if utf8.RuneCountInString(cfg.NoticeMarkdown) > maxInvoiceNoticeRunes {
		return invalidInvoiceConfig("notice_markdown", "invoice notice must be at most 10000 characters")
	}
	ids := make([]string, 0, len(cfg.ChannelInstanceIDs))
	seen := make(map[int64]bool, len(cfg.ChannelInstanceIDs))
	for _, rawID := range cfg.ChannelInstanceIDs {
		id, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
		if err != nil || id < 1 {
			return invalidInvoiceConfig("channel_instance_ids", "invoice channel IDs must be positive payment provider instance IDs")
		}
		if !seen[id] {
			ids = append(ids, strconv.FormatInt(id, 10))
			seen[id] = true
		}
	}
	cfg.ChannelInstanceIDs = ids
	return nil
}

func normalizeInvoiceTaxTiers(raw []InvoiceTaxTier, enabled bool) ([]InvoiceTaxTier, error) {
	if enabled && len(raw) == 0 {
		return nil, fmt.Errorf("an enabled invoice type requires at least one tax tier")
	}
	if len(raw) > maxInvoiceTaxTiers {
		return nil, fmt.Errorf("invoice tax tiers exceed the limit of %d", maxInvoiceTaxTiers)
	}
	tiers := append(make([]InvoiceTaxTier, 0, len(raw)), raw...)
	for _, tier := range tiers {
		if !rechargeBonusValueValid(tier.MinAmount, math.MaxFloat64) {
			return nil, fmt.Errorf("invoice tax tier minimum must be non-negative with at most two decimals")
		}
		if !rechargeBonusValueValid(tier.TaxRatePercent, 99.99) {
			return nil, fmt.Errorf("tax rate must be from 0 up to 100 percent with at most two decimals")
		}
	}
	sort.Slice(tiers, func(i, j int) bool { return tiers[i].MinAmount < tiers[j].MinAmount })
	for i := 1; i < len(tiers); i++ {
		if tiers[i].MinAmount == tiers[i-1].MinAmount {
			return nil, fmt.Errorf("duplicate invoice tax tier minimum: %v", tiers[i].MinAmount)
		}
	}
	return tiers, nil
}

func invalidInvoiceConfig(field, message string) error {
	return infraerrors.BadRequest("INVALID_INVOICE_CONFIG", message).WithMetadata(map[string]string{"field": field})
}

func normalizeInvoiceStorageConfig(cfg *PaymentInvoiceConfig) error {
	cfg.StorageSource = strings.TrimSpace(cfg.StorageSource)
	cfg.StorageBucket = strings.TrimSpace(cfg.StorageBucket)
	cfg.StoragePrefix = strings.Trim(strings.TrimSpace(cfg.StoragePrefix), "/")
	if cfg.StoragePrefix == "" {
		cfg.StoragePrefix = "invoices"
	}
	cfg.StoragePrefix += "/"
	if len(cfg.StoragePrefix) > 440 || strings.ContainsAny(cfg.StoragePrefix, "\\\r\n\x00") {
		return invalidInvoiceConfig("storage_prefix", "invoice storage prefix is invalid or too long")
	}
	for _, segment := range strings.Split(cfg.StoragePrefix, "/") {
		if segment == "." || segment == ".." {
			return invalidInvoiceConfig("storage_prefix", "invoice storage prefix cannot contain relative path segments")
		}
	}
	if cfg.FileRetentionDays < 0 || cfg.FileRetentionDays > maxInvoiceFileRetentionDays {
		return invalidInvoiceConfig("file_retention_days", "file retention days must be between 0 and 3650")
	}
	switch cfg.StorageSource {
	case "":
		cfg.StorageSource = InvoiceStorageReuseBackupS3
	case InvoiceStorageReuseBackupS3, InvoiceStorageReuseImageS3:
	case InvoiceStorageCustom:
		cfg.StorageEndpoint = strings.TrimSpace(cfg.StorageEndpoint)
		cfg.Region = strings.TrimSpace(cfg.Region)
		cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
		cfg.SecretAccessKey = strings.TrimSpace(cfg.SecretAccessKey)
		if cfg.StorageEndpoint != "" {
			u, err := url.Parse(cfg.StorageEndpoint)
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
				return invalidInvoiceConfig("storage_endpoint", "invoice storage endpoint must be an absolute HTTP(S) URL without credentials, query or fragment")
			}
		}
	default:
		return invalidInvoiceConfig("storage_source", "unsupported invoice storage source")
	}
	return nil
}

func (s *PaymentInvoiceConfigService) validateChannelIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if s.client == nil {
		return fmt.Errorf("invoice payment channels repository is unavailable")
	}
	instanceIDs := make([]int64, 0, len(ids))
	for _, rawID := range ids {
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil {
			return invalidInvoiceConfig("channel_instance_ids", "invalid invoice payment channel ID")
		}
		instanceIDs = append(instanceIDs, id)
	}
	instances, err := s.client.PaymentProviderInstance.Query().
		Where(paymentproviderinstance.IDIn(instanceIDs...), paymentproviderinstance.EnabledEQ(true)).All(ctx)
	if err != nil {
		return fmt.Errorf("load invoice payment channels: %w", err)
	}
	if len(instances) != len(ids) {
		return invalidInvoiceConfig("channel_instance_ids", "invoice payment channels must be enabled")
	}
	channels := PaymentConfigService{encryptionKey: s.providerEncryptionKey}
	for _, instance := range instances {
		if len(channels.invoiceEligibleMethods(instance)) == 0 {
			return invalidInvoiceConfig("channel_instance_ids", "invoice payment channels must offer a CNY payment method")
		}
	}
	return nil
}
