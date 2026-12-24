// goal_photo.spec.mjs: a photo of a goal is added, replaced and removed in the goal's form, and each state is
// still there after a reload (#328). sv0_artifact_sync.spec.mjs covers a photo on a second device.
import { test, expect, nav, openVia, afterSaved, reloadApp } from "./fixtures.mjs";

// Two pictures the browser can draw, told apart by their size: 2 by 1 and 3 by 1 pixels.
const picture = (page, width) =>
  page.evaluate((w) => {
    const canvas = Object.assign(document.createElement("canvas"), { width: w, height: 1 });
    canvas.getContext("2d").fillRect(0, 0, w, 1);
    return canvas.toDataURL("image/png").split(",")[1];
  }, width);

test("a goal's photo is added, replaced and removed, and each lasts through a reload", async ({ app }) => {
  test.setTimeout(240_000);
  await nav(app, "/goals");
  const card = app.locator('[data-testid^="goal-row-"][data-kind="financial"]').first();
  const id = (await card.getAttribute("data-testid")).slice("goal-row-".length);
  const onCard = app.getByTestId(`goal-row-${id}`).getByTestId(`goal-photo-${id}`);
  const dialog = app.locator('[role="dialog"]');

  const edit = app.getByTestId(`goal-edit-btn-${id}`);
  // Only an open card shows the photo, and a card is closed after a reload.
  const openCard = () => openVia(app, app.getByTestId(`goal-expand-${id}`), edit);
  const openEditor = async () => {
    await edit.click();
    await expect(dialog.getByTestId(`goal-add-photo-${id}`)).toBeVisible();
  };
  const choose = async (name, data) => {
    const [chooser] = await Promise.all([
      app.waitForEvent("filechooser"),
      dialog.getByTestId(`goal-add-photo-${id}`).click(),
    ]);
    await chooser.setFiles({ name, mimeType: "image/png", buffer: Buffer.from(data, "base64") });
  };
  // The picture is the chosen one, and the browser could draw it.
  const shows = async (frame, data, width) => {
    const image = frame.locator("img");
    await expect(image).toHaveAttribute("src", `data:image/png;base64,${data}`);
    await image.scrollIntoViewIfNeeded();
    await expect.poll(() => image.evaluate((img) => img.naturalWidth)).toBe(width);
  };
  const reload = async () => {
    await reloadApp(app);
    await nav(app, "/goals");
    await openCard();
  };

  const first = await picture(app, 2);
  const second = await picture(app, 3);
  await openCard();
  await expect(onCard).toHaveCount(0);

  await openEditor();
  await afterSaved(app, () => choose("first.png", first));
  await shows(dialog.getByTestId(`goal-photo-${id}`), first, 2);
  await reload();
  await shows(onCard, first, 2);

  await openEditor();
  await afterSaved(app, () => choose("second.png", second));
  await shows(dialog.getByTestId(`goal-photo-${id}`), second, 3);
  await reload();
  await shows(onCard, second, 3);

  await openEditor();
  await afterSaved(app, () => dialog.getByTestId(`goal-remove-photo-${id}`).click());
  await expect(dialog.getByTestId(`goal-photo-${id}`)).toHaveCount(0);
  await expect(dialog.getByTestId(`goal-remove-photo-${id}`)).toHaveCount(0);
  await reload();
  await expect(onCard).toHaveCount(0);
});
