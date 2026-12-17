package io.github.iammhador.vault;

import android.annotation.TargetApi;
import android.app.PendingIntent;
import android.app.slice.Slice;
import android.app.slice.SliceSpec;
import android.content.Context;
import android.content.Intent;
import android.graphics.drawable.Icon;
import android.net.Uri;
import android.os.Bundle;
import android.service.autofill.FillRequest;
import android.service.autofill.InlinePresentation;
import android.view.inputmethod.InlineSuggestionsRequest;
import android.widget.inline.InlinePresentationSpec;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * The chips the keyboard shows above its keys (Android 11+ inline
 * suggestions). Keyboards such as Gboard draw them with the androidx.autofill
 * "v1" template, so the content is a Slice in exactly that format: the same
 * URI, spec and hints as androidx.autofill.inline.v1.InlineSuggestionUi
 * (autofill 1.1.0), written out here so the app needs no library.
 */
@TargetApi(30)
final class InlineChip {
    private static final String V1 = "androidx.autofill.inline.ui.version:v1";
    private static final String VERSIONS_KEY = "androidx.autofill.inline.ui.version:key";

    private InlineChip() {}

    /** What the keyboard asked for: how many chips, and their sizes and style. */
    static final class Specs {
        final int max;
        private final List<InlinePresentationSpec> specs;

        private Specs(int max, List<InlinePresentationSpec> specs) { this.max = max; this.specs = specs; }

        InlinePresentationSpec spec(int i) { return specs.get(Math.min(i, specs.size() - 1)); }

        /** Null when the keyboard doesn't ask for chips or can't draw the v1 template. */
        static Specs from(FillRequest req) {
            InlineSuggestionsRequest ir = req.getInlineSuggestionsRequest();
            if (ir == null || ir.getMaxSuggestionCount() <= 0) return null;
            List<InlinePresentationSpec> s = ir.getInlinePresentationSpecs();
            if (s == null || s.isEmpty() || !supportsV1(s.get(0))) return null;
            return new Specs(ir.getMaxSuggestionCount(), s);
        }
    }

    private static boolean supportsV1(InlinePresentationSpec spec) {
        Bundle style = spec.getStyle();
        if (style == null) return false;
        ArrayList<String> v = style.getStringArrayList(VERSIONS_KEY);
        return v != null && v.contains(V1);
    }

    static InlinePresentation make(Context c, String title, String sub, InlinePresentationSpec spec, boolean pinned) {
        // Long-pressing a chip opens its "attribution": ONISM itself.
        PendingIntent attribution = PendingIntent.getActivity(c, 7,
                new Intent(c, AppActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE);
        Slice.Builder b = new Slice.Builder(Uri.parse("inline.slice"), new SliceSpec(V1, 1));
        Icon icon = Icon.createWithResource(c, R.drawable.ic_logo);
        icon.setTint(0xFFE8435F); // the ONISM red reads on light and dark keyboards
        b.addIcon(icon, null, Collections.singletonList("inline_start_icon"));
        b.addText(title, null, Collections.singletonList("inline_title"));
        if (sub != null && !sub.isEmpty()) b.addText(sub, null, Collections.singletonList("inline_subtitle"));
        b.addAction(attribution, new Slice.Builder(b).addHints(Collections.singletonList("inline_attribution")).build(), null);
        b.addText("ONISM: " + title, null, Collections.singletonList("inline_content_description"));
        return new InlinePresentation(b.build(), spec, pinned);
    }
}
