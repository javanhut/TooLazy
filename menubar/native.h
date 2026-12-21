// Questions and messages. Each waits for the person, on the main thread.

// Asks for a text, with suggestions separated by newlines. NULL if they'd rather
// not. The caller frees it.
char *tl_ask(const char *title, const char *detail, const char *suggestions, const char *first, const char *button);
// Asks for a text that's hidden as it's typed. NULL if they'd rather not. The caller
// frees it.
char *tl_ask_secret(const char *title, const char *detail, const char *button);
// Asks to confirm something. 1 is yes.
int tl_confirm(const char *title, const char *detail, const char *button);
void tl_tell(const char *title, const char *detail);
// The names of the apps with windows that are running, one per line. The caller
// frees it.
char *tl_running_apps(void);
// Lets Command-V and the like work in the questions.
void tl_edit_menu(void);
