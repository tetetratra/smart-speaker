import { HttpError } from "./protocol.ts";

// 起動準備中も含め、Claude Code と Codex を合計した同時実行数を制限する。
export class TaskSlots {
  #used = 0;
  #max: number;

  constructor(max: number) { this.#max = max; }

  acquire(): () => void {
    if (this.#used >= this.#max) throw new HttpError(429, "同時に動かせる作業の上限に達しています");
    this.#used++;
    let released = false;
    return () => {
      if (!released) this.#used--;
      released = true;
    };
  }
}
