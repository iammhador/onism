package io.github.iammhador.vault;

import android.content.Context;
import android.text.InputType;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputConnection;
import android.view.inputmethod.InputMethodManager;
import android.webkit.WebView;

/**
 * The app's WebView. While a terminal has the focus the page picks how the
 * keyboard behaves:
 * PLAIN: plain keys (no suggestions, nothing rewritten), like Termux.
 * SUGGEST: the normal keyboard with its word suggestions and swipe typing,
 * but no autocorrect and no capitals (they would rewrite commands).
 * Either way the keyboard is asked not to learn what is typed: passwords
 * are typed in terminals.
 */
final class TermWebView extends WebView {
    static final int PAGE = 0, PLAIN = 1, SUGGEST = 2;
    private volatile int mode = PAGE;

    TermWebView(Context c) { super(c); }

    @Override
    public InputConnection onCreateInputConnection(EditorInfo out) {
        InputConnection ic = super.onCreateInputConnection(out);
        if (ic == null || mode == PAGE) return ic;
        if (mode == PLAIN) {
            out.inputType = InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS;
        } else {
            // A single-line web text box without the autocorrect flag: keyboards
            // (Gboard and others built on Android's) then show suggestions but
            // never rewrite a typed word. Multi-line would turn autocorrect on.
            out.inputType = InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_WEB_EDIT_TEXT;
        }
        out.imeOptions |= EditorInfo.IME_FLAG_NO_EXTRACT_UI | EditorInfo.IME_FLAG_NO_FULLSCREEN | EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING;
        return ic;
    }

    /** The page says which keyboard the focused box wants. */
    void setMode(int m) {
        if (m < PAGE || m > SUGGEST) m = PAGE;
        if (mode == m) return;
        mode = m;
        InputMethodManager imm = getContext().getSystemService(InputMethodManager.class);
        if (imm != null) imm.restartInput(this);
    }
}
