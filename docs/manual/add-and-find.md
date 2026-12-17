# Add and find things

## Ways to add something

- **In the app:** open **Add**, choose what it is and where it goes, type, and select **Save**.
- **In one line:** open **Add** → **Quick line** and type `@work !tomorrow 10:00 reminder Send the invoice`.
- **From another app, on the phone:** select **Share** there, then **ONISM**. A link becomes a link, and text becomes a note.
- **From the home screen, on the phone:** add the widget in **Settings** → **Home screen**.
- **In a Linux terminal:** `onism note @work fix the logo`. See [Commands](commands.md).

## Which kind?

| Kind | For |
|---|---|
| **Note** | Anything to remember: ideas, decisions, what a client asked |
| **Reminder** | Something with a time |
| **Meeting** | A time, who it is with, and a link. It has an agenda and action items to tick. |
| **Login** | A username, an address and a password |
| **Link** | A web address worth keeping |
| **Work log** | One line about what you did today |
| **Server** | A computer you log in to over SSH |
| **Secret key** | One secret value, such as an API key |

## Where: places

A **workspace** is a big box. You start with two: `personal` and `work`. A **project** is a smaller box inside one, such as `work/webshop`.

- **New project:** select **New project** in the Add form and give it a name.
- **Project page:** select the place name on any item. The page shows everything of that project: what is coming, logins, notes and the log.
- **Finished with a project?** Select **Archive project** on its page. Everything in it is hidden, and its reminders and bills don't notify any more. You can bring it back.
- **Rename or delete a place:** **Settings** → **Advanced** → **Places**.

> **Careful:** deleting a project moves everything in it to the Trash for 30 days, on all your devices. **Deleting a workspace is final.** It destroys the key, and restoring a backup here doesn't bring it back. Only an old backup on a [new device](backups.md#on-a-new-device) can still open it.

## Tags

A tag connects things from different places: a person, or a topic such as `invoice`. Type tags in the **Tags** box, with commas between them.

## Find things

![The All tab with the filters open: by place, kind and tag](img/all.webp)

- **Search:** open **All** and type. ONISM looks in titles, text, tags and fields. It never shows a password in the results.
- **Filters:** choose a place, a kind or a tag. The filters in use stay visible next to the button. Select one to remove it.
- **Sort:** the word at the top right of the list changes the order.

## Open, change, delete

Open an item to see its buttons:

| Button | What it does |
|---|---|
| **Edit** | Changes the title, text, tags and fields |
| **Pin** | Keeps it at the top of Today and of every list |
| **Archive** | Hides it without deleting it. An archived reminder doesn't notify. Find it again with the **Archived** filter. |
| **Icon** | Another picture and colour |
| **Share** | Sends the text to another app. Passwords are never included. |
| **Delete** | Moves it to the Trash. You can bring it back for 30 days: **Settings** → **Trash**. |
