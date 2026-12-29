package gui

import (
	"net/http"

	"brr/ai"
)

// A model that was downloaded can be deleted from this computer again
// (ai.Kept). The dialog says what the chosen model takes on the disk, and
// deletes it after a second click; the model is then a download once more,
// and nothing else of the session changes.

// keptSize is what a model keeps on this computer, as a person reads it:
// "1.1 GB", or "" for a model with nothing to delete.
func keptSize(model ai.Provider) string {
	if kept, ok := model.(ai.Kept); ok {
		if bytes := kept.Kept(); bytes > 0 {
			return ai.Size(bytes)
		}
	}
	return ""
}

// removeModel deletes a downloaded model and answers with the picker as it
// is then. A model that is being downloaded has nothing to delete yet.
func (a *App) removeModel(id string) (any, int) {
	kept, ok := ai.Find(a.models(), id).(ai.Kept)
	if !ok || kept.Kept() == 0 {
		return fail(say("session.assist.model.nothing_kept", "This model keeps nothing on this computer.",
			"Error of AI assist when a model is to be deleted that has no downloaded file on the computer.")), http.StatusConflict
	}
	if err := kept.Remove(); err != nil {
		return fail(say("session.assist.model.not_deleted", "The model could not be deleted: {reason}",
			"Error of AI assist when the file of a downloaded model cannot be deleted; {reason} is what the system said.", "reason", err)), http.StatusInternalServerError
	}
	return a.assistState(a.models(), a.settings.Assist), 0
}
