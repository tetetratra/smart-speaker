// 自作アクション sync_switchbot_scenes の本体。既存スケジュールに紐付けて毎日実行する。
// シーンIDを関数名に含め、シーン名変更時も同じアクションIDで更新する。
const prefix = "switchbot_scene_";
const tag = "SwitchBotシーン";
const parameters = JSON.stringify({type: "object", properties: {}, additionalProperties: false});
const scriptPrefix = "const expected = ";
const scriptSuffix = `;
const listed = switchbot_list_scenes({});
if (listed.error || !Array.isArray(listed.scenes)) throw new Error(listed.error || "シーン一覧の取得に失敗しました");
const current = listed.scenes.find(scene => scene.id === expected.id);
if (!current || current.name !== expected.name) throw new Error("シーンが変更されました。シーン同期を実行してください");
return switchbot_execute_scene({scene_name: expected.name});`;

function sceneScript(scene) {
  return scriptPrefix + JSON.stringify({id: scene.id, name: scene.name}) + scriptSuffix;
}

function checked(result) {
  if (!result || result.error) throw new Error(result && result.error || "アクションの結果を取得できません");
  return result;
}

function actionName(id) {
  // ハイフンだけを変換するため、異なる有効なIDが同名にならない。
  if (typeof id !== "string" || !/^[a-zA-Z0-9-]+$/.test(id)) throw new Error("シーンIDが不正です");
  const name = prefix + id.replace(/-/g, "_");
  if (name.length > 64) throw new Error("シーンIDが長すぎます");
  return name;
}

function spec(scene, name, previous) {
  return {
    name: name,
    description: "SwitchBotのシーン「" + scene.name + "」を実行する。",
    short_description: scene.name,
    parameters: parameters,
    script: sceneScript(scene),
    tags: previous ? [...previous.tags] : [tag],
    ai_callable: previous ? previous.ai_callable : false,
  };
}

// タグと生成した名前・スクリプトをすべて確認し、手作業で作ったアクションと混同しない。
function managed(action) {
  if (action.kind !== "custom" || !Array.isArray(action.tags) || !action.tags.includes(tag)
      || !action.name.startsWith(prefix) || !action.script.startsWith(scriptPrefix)
      || !action.script.endsWith(scriptSuffix)) return false;
  try {
    const scene = JSON.parse(action.script.slice(scriptPrefix.length, -scriptSuffix.length));
    return typeof scene.name === "string" && action.name === actionName(scene.id) && action.script === sceneScript(scene);
  } catch (_) {
    return false;
  }
}

const current = checked(switchbot_list_scenes({})).scenes;
if (!Array.isArray(current)) throw new Error("シーン一覧が不正です");
const desired = new Map();
const sceneNames = new Set();
// 全件の形・重複を検証してから登録・削除の処理に進む。
for (const scene of current) {
  if (!scene || typeof scene.name !== "string" || scene.name.trim() === "") throw new Error("シーン名が不正です");
  const name = actionName(scene.id);
  if (desired.has(name) || sceneNames.has(scene.name)) throw new Error("シーンIDまたはシーン名が重複しています");
  desired.set(name, scene);
  sceneNames.add(scene.name);
}

const existing = new Map();
const names = checked(list_actions({})).actions;
if (!Array.isArray(names)) throw new Error("アクション一覧が不正です");
for (const name of names) {
  if (!name.startsWith(prefix)) continue;
  const action = checked(show_action({name: name})).action;
  if (!action || action.name !== name || !action.id || existing.has(name)) throw new Error("アクションの詳細を確認できません");
  existing.set(name, action);
}
// 自動生成ではない同名アクションを上書き・削除しない。
for (const name of desired.keys()) {
  if (existing.has(name) && !managed(existing.get(name))) throw new Error("自動同期外のアクションと名前が重複しています: " + name);
}

// ツールが返すJSONオブジェクトのキー順に依存せず、再取得した定義と比較する。
function canonical(value) {
  return JSON.stringify(value, (_, item) => item && typeof item === "object" && !Array.isArray(item)
    ? Object.fromEntries(Object.keys(item).sort().map(key => [key, item[key]])) : item);
}

function checkedCurrent(name, before) {
  const latest = checked(show_action({name: name})).action;
  if (!latest || !managed(latest) || canonical(latest) !== canonical(before)) {
    throw new Error("同期中にアクションが変更されました: " + name);
  }
  return latest;
}

const result = {created: 0, updated: 0, deleted: 0, unchanged: 0};
for (const [name, scene] of desired) {
  const before = existing.get(name);
  const next = spec(scene, name, before);
  if (!before) {
    checked(register_action(next));
    result.created++;
  } else if (before.description !== next.description || before.short_description !== next.short_description
      || before.script !== next.script) {
    // タグ・AI公開設定は利用者が追加・変更した値を保持する。
    // 引数スキーマも既存設定を再登録する。自動生成直後のシーンアクションには引数がない。
    next.parameters = JSON.stringify(before.parameters);
    const latest = checkedCurrent(name, before);
    checked(update_action({...next, id: latest.id}));
    result.updated++;
  } else {
    result.unchanged++;
  }
}
// 新規作成・更新がすべて成功した後だけ、消えたシーンの同期対象を削除する。
for (const [name, action] of existing) {
  if (!desired.has(name) && managed(action)) {
    const latest = checkedCurrent(name, action);
    checked(delete_action({id: latest.id}));
    result.deleted++;
  }
}
return result;
