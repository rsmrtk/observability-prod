// Package config завантажує типізований конфіг стеку один раз і валідує його на старті.
// Жодних розкиданих config.Get по коду: компоненти отримують готові структури.
package config

import (
	"fmt"
	"regexp"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

// AllowedRegion: SCP акаунта дозволяє лише eu-north-1.
const AllowedRegion = "eu-north-1"

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{2,24}$`)

// Base спільний для всіх проєктів. Задається ключем `base` у Pulumi.<stack>.yaml.
type Base struct {
	Name   string `json:"name"`   // логічний префікс ресурсів (prod-sim)
	Region string `json:"region"` // лише eu-north-1
	Env    string `json:"env"`    // dev | stage | prod
	Owner  string `json:"owner"`
	// Org використовується у повних іменах StackReference (organization/<project>/<stack>)
	Org string `json:"org"`
}

func (b Base) Validate() error {
	if !nameRe.MatchString(b.Name) {
		return fmt.Errorf("base.name %q: очікується ^[a-z][a-z0-9-]{2,24}$", b.Name)
	}
	if b.Region != AllowedRegion {
		return fmt.Errorf("base.region %q: SCP дозволяє лише %s", b.Region, AllowedRegion)
	}
	switch b.Env {
	case "dev", "stage", "prod":
	default:
		return fmt.Errorf("base.env %q: dev|stage|prod", b.Env)
	}
	return nil
}

// Validator реалізують усі типізовані секції конфігу.
type Validator interface{ Validate() error }

// Load читає секцію key у T, підставляє значення за замовчуванням (def) і валідує.
func Load[T Validator](ctx *pulumi.Context, key string, def T) (T, error) {
	cfg := config.New(ctx, "")
	v := def
	if err := cfg.TryObject(key, &v); err != nil {
		// TryObject повертає помилку і коли ключа немає: відрізняємо через Get
		if cfg.Get(key) != "" {
			return v, fmt.Errorf("config %q: %w", key, err)
		}
		v = def
	}
	if err := v.Validate(); err != nil {
		return v, fmt.Errorf("config %q: %w", key, err)
	}
	return v, nil
}

// LoadBase з розумними значеннями за замовчуванням для стенда.
func LoadBase(ctx *pulumi.Context) (Base, error) {
	return Load(ctx, "base", Base{Name: "prod-sim", Region: AllowedRegion, Env: "prod", Owner: "me", Org: "organization"})
}

// Tags єдині теги, які провайдер ставить на все (default tags).
func (b Base) Tags(stack string) map[string]string {
	return map[string]string{"Project": b.Name, "Owner": b.Owner, "Env": b.Env, "Stack": stack, "ManagedBy": "pulumi", "TTL": "ephemeral"}
}
