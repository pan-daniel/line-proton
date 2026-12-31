package application

import (
	"context"
	"log/slog"

	"github.com/pan-daniel/line-proton/internal/domain/emojifont"
	"github.com/pan-daniel/line-proton/internal/domain/prefix"
)

type EmojiProvisioner struct {
	target    prefix.FontTarget
	registry  RegistryImporter
	fontView  FontView
	emojiHint string
	logger    *slog.Logger
}

func NewEmojiProvisioner(target prefix.FontTarget, registry RegistryImporter, fontView FontView, emojiHint string, logger *slog.Logger) EmojiProvisioner {
	return EmojiProvisioner{target: target, registry: registry, fontView: fontView, emojiHint: emojiHint, logger: logger}
}

func (provisioner EmojiProvisioner) Apply(ctx context.Context) error {
	emoji := provisioner.fontView.EmojiFont()
	if err := provisioner.installColorEmojiFont(emoji); err != nil {
		return err
	}
	if !emoji.Color() && provisioner.emojiHint != "" {
		provisioner.logger.Warn("no COLRv0 color emoji font found; using monochrome fallback", "fallback", emoji.Family(), "hint", provisioner.emojiHint)
	}
	if emoji.Family() == "" {
		return nil
	}
	return provisioner.registry.Import(ctx, emojifont.Patch(emoji))
}

func (provisioner EmojiProvisioner) Ensure(ctx context.Context) error {
	userRegistry, err := provisioner.target.ReadUserRegistry()
	if err != nil {
		return err
	}
	systemRegistry, err := provisioner.target.ReadSystemRegistry()
	if err != nil {
		return err
	}
	emoji := provisioner.fontView.EmojiFont()
	if emojifont.AppliedIn(userRegistry, systemRegistry, emoji.Family()) {
		return nil
	}
	if err := provisioner.installColorEmojiFont(emoji); err != nil {
		return err
	}
	return provisioner.registry.Import(ctx, emojifont.Patch(emoji))
}

func (provisioner EmojiProvisioner) installColorEmojiFont(emoji emojifont.Font) error {
	if !emoji.Color() || emoji.Path() == "" {
		return nil
	}
	return provisioner.target.AddFonts([]string{emoji.Path()})
}
