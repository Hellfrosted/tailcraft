package io.github.refinedchicken.tailcraft.mixin;

import io.github.refinedchicken.tailcraft.client.LanHost;
import net.minecraft.client.gui.screens.Screen;
import net.minecraft.client.gui.screens.ShareToLanScreen;
import net.minecraft.client.gui.components.Tooltip;
import net.minecraft.client.gui.components.CycleButton;
import net.minecraft.network.chat.Component;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Unique;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

/**
 * Adds a "Tailcraft: ON/OFF" toggle under the port field. "Start LAN World" closes the screen
 * with setScreen(null) and never calls onClose(), so onClose() only runs on Cancel/Escape, which is
 * where an armed toggle is disarmed.
 */
@Mixin(ShareToLanScreen.class)
abstract class OpenToLanScreenMixin extends Screen {
    @Unique private boolean tailcraft$share;

    private OpenToLanScreenMixin(Component title) {
        super(title);
    }

    @Inject(method = "init", at = @At("TAIL"))
    private void tailcraft$addToggle(CallbackInfo ci) {
        LanHost.INSTANCE.setShareOnOpen(tailcraft$share);
        addRenderableWidget(CycleButton.onOffBuilder(tailcraft$share)
                .withTooltip(value -> Tooltip.create(Component.translatable("tailcraft.lan.tooltip")))
                .create(width / 2 - 75, 186, 150, 20, Component.translatable("tailcraft.lan.toggle"), (button, share) -> {
                    tailcraft$share = share;
                    LanHost.INSTANCE.setShareOnOpen(share);
                }));
    }

    @Inject(method = "onClose", at = @At("HEAD"))
    private void tailcraft$disarm(CallbackInfo ci) {
        LanHost.INSTANCE.setShareOnOpen(false);
    }
}
