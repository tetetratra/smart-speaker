package memory

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

func TestCreatorHookPassesSnapshotToOperationCreator(t *testing.T) {
	history := &fakeHistory{records: []types.ConversationInput{{ID: "rec-1", Role: types.RoleUser, Record: types.ConversationRecord{Text: "朝はコーヒー"}}}}
	creator := &fakeOperationCreator{operations: []Operation{{Action: OperationAdd, Content: "ユーザーは朝にコーヒーを飲む"}}}
	store := &fakeMemoryWriter{}
	hook := mustCreatorHook(t, history, creator, store)

	if err := hook.Exec(context.Background()); err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !reflect.DeepEqual(creator.records, history.records) {
		t.Fatalf("creator records = %#v, want %#v", creator.records, history.records)
	}
	if len(store.inputs) != 1 {
		t.Fatalf("upsert count = %d, want 1", len(store.inputs))
	}
	input := store.inputs[0]
	if input.Content != "ユーザーは朝にコーヒーを飲む" {
		t.Fatalf("upsert input = %#v", input)
	}
}

func TestCreatorHookPassesExistingMemoriesAndAppliesOperations(t *testing.T) {
	creator := &fakeOperationCreator{operations: []Operation{
		{Action: OperationUpdate, TargetID: "1", Content: "ユーザーは横浜に住んでいる"},
		{Action: OperationDelete, TargetID: "2"},
		{Action: OperationAdd, Content: "ユーザーは寿司が好き"},
	}}
	store := &fakeMemoryWriter{records: []Record{
		{ID: "1788926855608507735-3", Content: "ユーザーは東京に住んでいる"},
		{ID: "1789095948492476660-8", Content: "ユーザーは朝にコーヒーを飲む"},
	}}
	hook := mustCreatorHook(t, &fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "横浜に引っ越した"}}}}, creator, store)

	applied, err := hook.ExecRecords(context.Background(), hook.history.records)
	if err != nil {
		t.Fatalf("ExecRecords() error = %v", err)
	}
	if want := (appliedCounts{added: 1, updated: 1, deleted: 1}); applied != want {
		t.Fatalf("applied = %+v, want %+v", applied, want)
	}
	// LLM には長い store ID ではなく短い参照番号を渡す。
	wantExisting := []ExistingMemory{{ID: "1", Content: "ユーザーは東京に住んでいる"}, {ID: "2", Content: "ユーザーは朝にコーヒーを飲む"}}
	if !reflect.DeepEqual(creator.existing, wantExisting) {
		t.Fatalf("existing = %#v, want %#v", creator.existing, wantExisting)
	}
	update, ok := store.updates["1788926855608507735-3"]
	if !ok || update.Content != "ユーザーは横浜に住んでいる" {
		t.Fatalf("updates = %#v", store.updates)
	}
	if !reflect.DeepEqual(store.deletes, []string{"1789095948492476660-8"}) {
		t.Fatalf("deletes = %#v", store.deletes)
	}
	if len(store.inputs) != 1 || store.inputs[0].Content != "ユーザーは寿司が好き" {
		t.Fatalf("upserts = %#v", store.inputs)
	}
}

func TestCreatorHookRejectsUnknownTargetIDs(t *testing.T) {
	store := &fakeMemoryWriter{records: []Record{{ID: "m-1", Content: "既存"}}}
	hook := mustCreatorHook(
		t,
		&fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}},
		&fakeOperationCreator{operations: []Operation{
			{Action: OperationUpdate, TargetID: "9", Content: "存在しない参照の更新"},
			{Action: OperationDelete, TargetID: "m-1"},
			{Action: OperationDelete, TargetID: "1"},
		}},
		store,
	)
	err := hook.Exec(context.Background())
	if err == nil || !strings.Contains(err.Error(), `"9"`) || !strings.Contains(err.Error(), `"m-1"`) {
		t.Fatalf("Exec() error = %v, want unknown target id errors", err)
	}
	if len(store.updates) != 0 {
		t.Fatalf("updates = %#v, want none", store.updates)
	}
	if !reflect.DeepEqual(store.deletes, []string{"m-1"}) {
		t.Fatalf("deletes = %#v, want [m-1]", store.deletes)
	}
}

func TestCreatorHookAppliesOnlyFirstOperationPerTarget(t *testing.T) {
	tests := []struct {
		name        string
		operations  []Operation
		wantUpdates map[string]UpdateInput
		wantDeletes []string
	}{
		{
			name:        "delete then update",
			operations:  []Operation{{Action: OperationDelete, TargetID: "1"}, {Action: OperationUpdate, TargetID: "1", Content: "B"}},
			wantDeletes: []string{"m-1"},
		},
		{
			name:        "update then delete",
			operations:  []Operation{{Action: OperationUpdate, TargetID: "1", Content: "A"}, {Action: OperationDelete, TargetID: "1"}},
			wantUpdates: map[string]UpdateInput{"m-1": {Content: "A"}},
		},
		{
			name:        "update twice",
			operations:  []Operation{{Action: OperationUpdate, TargetID: "1", Content: "A"}, {Action: OperationUpdate, TargetID: "1", Content: "B"}},
			wantUpdates: map[string]UpdateInput{"m-1": {Content: "A"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeMemoryWriter{records: []Record{{ID: "m-1", Content: "既存"}}}
			hook := mustCreatorHook(t, &fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}}, &fakeOperationCreator{operations: tt.operations}, store)
			err := hook.Exec(context.Background())
			if err == nil || !strings.Contains(err.Error(), "already modified") {
				t.Fatalf("Exec() error = %v, want already modified error", err)
			}
			if !reflect.DeepEqual(store.updates, tt.wantUpdates) {
				t.Fatalf("updates = %#v, want %#v", store.updates, tt.wantUpdates)
			}
			if !reflect.DeepEqual(store.deletes, tt.wantDeletes) {
				t.Fatalf("deletes = %#v, want %#v", store.deletes, tt.wantDeletes)
			}
		})
	}
}

func TestCreatorHookSkipsRecordsChangedWhileCreatingOperations(t *testing.T) {
	base := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	store := &fakeMemoryWriter{records: []Record{
		{ID: "m-1", Content: "手動で編集される記憶", UpdatedAt: base},
		{ID: "m-2", Content: "手動で削除される記憶", UpdatedAt: base},
		{ID: "m-3", Content: "変わらない記憶", UpdatedAt: base},
	}}
	creator := &fakeOperationCreator{
		operations: []Operation{
			{Action: OperationUpdate, TargetID: "1", Content: "LLMの更新"},
			{Action: OperationDelete, TargetID: "2"},
			{Action: OperationUpdate, TargetID: "3", Content: "LLMの更新3"},
		},
		// LLM の応答を待つ間に管理画面で編集・削除された状況を再現する。
		onCreate: func() {
			store.records[0].Content = "手動の編集"
			store.records[0].UpdatedAt = base.Add(time.Second)
			store.records = append(store.records[:1], store.records[2:]...)
		},
	}
	hook := mustCreatorHook(t, &fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}}, creator, store)

	err := hook.Exec(context.Background())
	if err == nil || strings.Count(err.Error(), "changed while creating operations") != 2 {
		t.Fatalf("Exec() error = %v, want 2 conflict errors", err)
	}
	if !reflect.DeepEqual(store.updates, map[string]UpdateInput{"m-3": {Content: "LLMの更新3"}}) {
		t.Fatalf("updates = %#v, want only m-3", store.updates)
	}
	if len(store.deletes) != 0 {
		t.Fatalf("deletes = %#v, want none", store.deletes)
	}
}

func TestCreatorHookDeletesInsteadOfUpdatingToDuplicateContent(t *testing.T) {
	store := &fakeMemoryWriter{records: []Record{
		{ID: "m-1", Content: "ユーザーは東京に住んでいる"},
		{ID: "m-2", Content: "ユーザーは大阪に住んでいる"},
	}}
	hook := mustCreatorHook(
		t,
		&fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}},
		&fakeOperationCreator{operations: []Operation{{Action: OperationUpdate, TargetID: "2", Content: " ユーザーは東京に住んでいる "}}},
		store,
	)
	applied, err := hook.ExecRecords(context.Background(), hook.history.records)
	if err != nil {
		t.Fatalf("ExecRecords() error = %v", err)
	}
	// 実際に行ったのは削除なので、削除として数える。
	if want := (appliedCounts{deleted: 1}); applied != want {
		t.Fatalf("applied = %+v, want %+v", applied, want)
	}
	if len(store.updates) != 0 || !reflect.DeepEqual(store.deletes, []string{"m-2"}) {
		t.Fatalf("updates = %#v, deletes = %#v, want only delete m-2", store.updates, store.deletes)
	}
}

func TestCreatorHookSkipsEmptyHistoryAndEmptyOperations(t *testing.T) {
	t.Run("empty history", func(t *testing.T) {
		creator := &fakeOperationCreator{}
		hook := mustCreatorHook(t, &fakeHistory{}, creator, &fakeMemoryWriter{})
		if err := hook.Exec(context.Background()); err != nil {
			t.Fatalf("Exec() error = %v", err)
		}
		if creator.called {
			t.Fatal("operation creator was called")
		}
	})

	t.Run("empty operations", func(t *testing.T) {
		store := &fakeMemoryWriter{}
		hook := mustCreatorHook(t, &fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "雑談"}}}}, &fakeOperationCreator{}, store)
		if err := hook.Exec(context.Background()); err != nil {
			t.Fatalf("Exec() error = %v", err)
		}
		if len(store.inputs) != 0 {
			t.Fatalf("upsert inputs = %#v, want empty", store.inputs)
		}
	})
}

func TestCreatorHookReturnsOperationCreatorError(t *testing.T) {
	wantErr := errors.New("openai failed")
	hook := mustCreatorHook(
		t,
		&fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}},
		&fakeOperationCreator{err: wantErr},
		&fakeMemoryWriter{},
	)
	err := hook.Exec(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("Exec() error = %v, want %v", err, wantErr)
	}
}

func TestCreatorHookContinuesOperationErrors(t *testing.T) {
	upsertErr := errors.New("upsert failed")
	store := &fakeMemoryWriter{errByContent: map[string]error{"保存で失敗する記憶": upsertErr}}
	hook := mustCreatorHook(
		t,
		&fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "test"}}}},
		&fakeOperationCreator{operations: []Operation{
			{Action: OperationAdd, Content: "保存で失敗する記憶"},
			{Action: OperationAdd, Content: "保存できる記憶"},
		}},
		store,
	)

	err := hook.Exec(context.Background())
	if !errors.Is(err, upsertErr) {
		t.Fatalf("Exec() error = %v, want upsert error", err)
	}
	if got, want := len(store.inputs), 2; got != want {
		t.Fatalf("upsert count = %d, want %d", got, want)
	}
	if store.inputs[1].Content != "保存できる記憶" {
		t.Fatalf("second upsert = %#v", store.inputs[1])
	}
}

func TestNewCreatorHookValidatesConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  CreatorHookConfig
		want string
	}{
		{name: "operation creator", cfg: CreatorHookConfig{}, want: "operation creator is required"},
		{name: "memory", cfg: CreatorHookConfig{OperationCreator: &fakeOperationCreator{}}, want: "memory is required"},
		{name: "deliver", cfg: CreatorHookConfig{OperationCreator: &fakeOperationCreator{}, Memory: &fakeMemoryWriter{}}, want: "deliver is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewCreatorHook(tt.cfg)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

// testHookは、固定した履歴（fakeHistory）で ExecRecords を呼ぶためのテスト用の包み。
type testHook struct {
	*CreatorHook
	history *fakeHistory
}

func (h testHook) Exec(ctx context.Context) error {
	_, err := h.ExecRecords(ctx, h.history.records)
	return err
}

// 古くなった記憶を見分けられるよう、保存済みメモリの更新日時を日本時間で渡す。
func TestCreatorHookPassesUpdatedAtInJapanTime(t *testing.T) {
	creator := &fakeOperationCreator{}
	store := &fakeMemoryWriter{records: []Record{
		{ID: "1", Content: "ユーザーの2026-11-01の天気は晴れ", UpdatedAt: time.Date(2026, 11, 1, 0, 30, 0, 0, time.UTC)},
	}}
	hook := mustCreatorHook(t, &fakeHistory{records: []types.ConversationInput{{Role: types.RoleUser, Record: types.ConversationRecord{Text: "おはよう"}}}}, creator, store)
	if err := hook.Exec(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(creator.existing) != 1 || creator.existing[0].UpdatedAt != "2026-11-01T09:30:00+09:00" {
		t.Fatalf("existing = %#v", creator.existing)
	}
}

func mustCreatorHook(t *testing.T, history *fakeHistory, creator *fakeOperationCreator, store *fakeMemoryWriter) testHook {
	t.Helper()
	hook, err := NewCreatorHook(CreatorHookConfig{
		OperationCreator: creator,
		Memory:           store,
		Deliver:          func(context.Context, types.ConversationInput) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewCreatorHook() error = %v", err)
	}
	return testHook{CreatorHook: hook, history: history}
}

// fakeHistoryは、メモリ化のために取り出す会話履歴の代わり。
type fakeHistory struct {
	records []types.ConversationInput
}

type fakeOperationCreator struct {
	onCreate   func()
	called     bool
	records    []types.ConversationInput
	existing   []ExistingMemory
	operations []Operation
	err        error
}

func (f *fakeOperationCreator) CreateOperations(ctx context.Context, records []types.ConversationInput, existing []ExistingMemory) ([]Operation, error) {
	f.called = true
	f.records = append([]types.ConversationInput(nil), records...)
	f.existing = append([]ExistingMemory(nil), existing...)
	if f.onCreate != nil {
		f.onCreate()
	}
	if f.err != nil {
		return nil, f.err
	}
	return append([]Operation(nil), f.operations...), nil
}

type fakeMemoryWriter struct {
	records      []Record
	inputs       []UpsertInput
	updates      map[string]UpdateInput
	deletes      []string
	errByContent map[string]error
}

func (f *fakeMemoryWriter) Snapshot() []Record {
	return append([]Record(nil), f.records...)
}

func (f *fakeMemoryWriter) Upsert(input UpsertInput) (Record, UpsertResult, error) {
	f.inputs = append(f.inputs, input)
	if err := f.errByContent[input.Content]; err != nil {
		return Record{}, UpsertResult{}, err
	}
	return Record{Content: input.Content}, UpsertResult{Created: true}, nil
}

func (f *fakeMemoryWriter) Update(id string, input UpdateInput) (Record, error) {
	if f.updates == nil {
		f.updates = map[string]UpdateInput{}
	}
	f.updates[id] = input
	for i := range f.records {
		if f.records[i].ID == id {
			f.records[i].Content = input.Content
			f.records[i].UpdatedAt = f.records[i].UpdatedAt.Add(time.Second)
		}
	}
	return Record{ID: id, Content: input.Content}, nil
}

func (f *fakeMemoryWriter) Delete(id string) error {
	f.deletes = append(f.deletes, id)
	for i := range f.records {
		if f.records[i].ID == id {
			f.records = append(f.records[:i], f.records[i+1:]...)
			break
		}
	}
	return nil
}

// testNow は、メモリ化のテストで「今」とする日時。
var testNow = time.Date(2026, 11, 15, 12, 0, 0, 0, japanLocation)

// at は、testNow から ago だけ前に作られた記録を作る。
func at(id string, ago time.Duration) types.ConversationInput {
	return types.ConversationInput{ID: id, Role: types.RoleUser, CreatedAt: testNow.Add(-ago), Record: types.ConversationRecord{Text: "話した内容"}}
}

func newTestHistory(t *testing.T, records ...types.ConversationInput) *conversationhistory.Store {
	t.Helper()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "conversation_history.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if err := history.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	return history
}

// memorizeHook は、メモリ化したことを知らせる記録の送り先（notices）をテストから読めるようにした包み。
type memorizeHook struct {
	*CreatorHook
	notices chan types.ConversationInput
}

func newMemorizeHook(t *testing.T, creator *fakeOperationCreator, maxHistoryBytes int) memorizeHook {
	t.Helper()
	notices := make(chan types.ConversationInput, 1)
	hook, err := NewCreatorHook(CreatorHookConfig{
		OperationCreator: creator,
		Memory:           &fakeMemoryWriter{},
		Deliver: func(_ context.Context, input types.ConversationInput) error {
			notices <- input
			return nil
		},
		MaxHistoryBytes: maxHistoryBytes,
		Now:             func() time.Time { return testNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	return memorizeHook{CreatorHook: hook, notices: notices}
}

func historyIDs(history *conversationhistory.Store) []string {
	var ids []string
	for _, record := range history.Snapshot() {
		ids = append(ids, record.ID)
	}
	return ids
}

func waitHistory(t *testing.T, history *conversationhistory.Store, want ...string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		got := historyIDs(history)
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("history = %v, want %v", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitNotice は、メモリ化が終わって知らせの記録が届くまで待つ。知らせは通常の履歴から退避したあとに届く。
func (h memorizeHook) waitNotice(t *testing.T) types.ConversationInput {
	t.Helper()
	select {
	case input := <-h.notices:
		return input
	case <-time.After(time.Second):
		t.Fatal("メモリ化したことを知らせる記録が届きません")
		return types.ConversationInput{}
	}
}

func recordIDs(records []types.ConversationInput) []string {
	var ids []string
	for _, record := range records {
		ids = append(ids, record.ID)
	}
	return ids
}

// 履歴がしきい値を超えたら古い塊を丸ごとメモリ化し、処理後に件数付きの知らせを届ける。
func TestMemorizeOldNotifiesAfterExtractingOldChunks(t *testing.T) {
	history := newTestHistory(t,
		at("a1", 50*time.Hour), at("a2", 49*time.Hour),
		at("b1", 24*time.Hour+10*time.Minute), at("b2", 23*time.Hour+50*time.Minute),
		at("c1", time.Hour),
	)
	done := make(chan struct{})
	creator := &fakeOperationCreator{onCreate: func() { close(done) }}
	creator.operations = []Operation{{Action: OperationAdd, Content: "ユーザーは寿司が好き"}, {Action: OperationAdd, Content: "ユーザーは猫を飼っている"}}
	hook := newMemorizeHook(t, creator, conversation.HistoryBytes(history.Snapshot()[2:4]))
	hook.MemorizeOld(context.Background(), history)
	<-done
	if got := recordIDs(creator.records); !slices.Equal(got, []string{"a1", "a2"}) {
		t.Fatalf("extracted = %v, want [a1 a2]", got)
	}
	// 通常の履歴から退避したあと、メモリ化したことを会話へ届ける。モデルには伝えず、画面にだけ出す。
	input := hook.waitNotice(t)
	if ids := historyIDs(history); !slices.Equal(ids, []string{"b1", "b2", "c1"}) {
		t.Fatalf("history = %v", ids)
	}
	if !input.ModelAlreadyKnows || input.UserAlreadyKnows || input.ModelShouldRespond || input.Subscribable {
		t.Fatalf("input = %#v", input)
	}
	notice := input
	if !strings.HasPrefix(notice.ID, "memorize/") || notice.Role != types.RoleSystem || notice.Source != NoticeSource || !notice.CreatedAt.Equal(testNow) {
		t.Fatalf("notice = %#v", notice)
	}
	if want := "11月13日 11:00 までの会話を長期メモリにしました（追加2件・更新0件・削除0件）。"; notice.TextRecord().Text != want {
		t.Fatalf("notice text = %q, want %q", notice.TextRecord().Text, want)
	}
}

// 履歴がしきい値を超えるなら古い塊から足していき、超えなくなったら止める。
func TestMemorizeOldExtractsChunksUntilHistoryFits(t *testing.T) {
	history := newTestHistory(t,
		at("a1", 5*time.Hour), at("a2", 5*time.Hour-time.Minute),
		at("b1", 3*time.Hour),
		at("c1", time.Hour),
	)
	size := conversation.HistoryBytes(history.Snapshot()[2:3])
	done := make(chan struct{})
	creator := &fakeOperationCreator{onCreate: func() { close(done) }}
	// 塊Aを除けば収まる大きさにする。
	hook := newMemorizeHook(t, creator, size)
	hook.MemorizeOld(context.Background(), history)
	<-done
	if got := recordIDs(creator.records); !slices.Equal(got, []string{"a1", "a2"}) {
		t.Fatalf("extracted = %v, want [a1 a2]", got)
	}
	hook.waitNotice(t)
}

// 容量を超えていても、次の会話が始まるまでは今の塊をメモリ化しない。
func TestMemorizeOldKeepsCurrentChunk(t *testing.T) {
	history := newTestHistory(t, at("a1", time.Hour), at("a2", 50*time.Minute))
	creator := &fakeOperationCreator{}
	hook := newMemorizeHook(t, creator, 1)
	hook.MemorizeOld(context.Background(), history)
	if creator.called || len(history.Snapshot()) != 2 {
		t.Fatal("今回の会話をメモリ化しました")
	}
}

// 抽出の最中に届いた記録は、完了後も通常の履歴に残す。
func TestMemorizeOldKeepsRecordsAddedDuringExtraction(t *testing.T) {
	history := newTestHistory(t, at("old", 48*time.Hour), at("recent", time.Hour))
	entered, release := make(chan struct{}), make(chan struct{})
	creator := &fakeOperationCreator{onCreate: func() { close(entered); <-release }}
	hook := newMemorizeHook(t, creator, 1)
	hook.MemorizeOld(context.Background(), history)
	<-entered
	if got := recordIDs(creator.records); !slices.Equal(got, []string{"old"}) {
		close(release)
		t.Fatalf("extracted = %v, want [old]", got)
	}
	if err := history.Append(types.ConversationInput{ID: "new", Record: types.ConversationRecord{Text: "次の会話"}}); err != nil {
		t.Fatal(err)
	}
	close(release)
	hook.waitNotice(t)
	if got := historyIDs(history); !slices.Equal(got, []string{"recent", "new"}) {
		t.Fatalf("history = %v", got)
	}
}

// メモリ化したことを知らせる記録は、それ自体をメモリにしない。容量を超えたら退避するだけで、新しい知らせも足さない。
func TestMemorizeOldArchivesOldNoticesWithoutExtractingThem(t *testing.T) {
	notice := at("memorize/1", 30*time.Hour)
	notice.Role, notice.Source = types.RoleSystem, NoticeSource
	history := newTestHistory(t, notice, at("recent", time.Hour))
	creator := &fakeOperationCreator{}
	hook := newMemorizeHook(t, creator, 1)
	hook.MemorizeOld(context.Background(), history)
	waitHistory(t, history, "recent")
	time.Sleep(50 * time.Millisecond)
	if creator.called {
		t.Fatal("知らせの記録を抽出に渡しました")
	}
	if len(hook.notices) > 0 {
		t.Fatal("知らせだけを退避したのに、新しい知らせを届けました")
	}
}

func TestMemorizeOldKeepsRecordsWhenExtractionFails(t *testing.T) {
	history := newTestHistory(t, at("old", 48*time.Hour), at("recent", time.Hour))
	done := make(chan struct{})
	creator := &fakeOperationCreator{err: errors.New("抽出失敗"), onCreate: func() { close(done) }}
	hook := newMemorizeHook(t, creator, 1)
	hook.MemorizeOld(context.Background(), history)
	<-done
	input := hook.waitNotice(t)
	if input.Error != "抽出失敗" || input.UserAlreadyKnows || !input.ModelAlreadyKnows {
		t.Fatal(input)
	}
	waitHistory(t, history, "old", "recent")
}

// 一部の操作を反映できなくても抽出は済んでいるため、再試行で追加を重複させないよう履歴を退避する。
func TestMemorizeOldArchivesRecordsWhenOperationsArePartiallyApplied(t *testing.T) {
	history := newTestHistory(t, at("old", 48*time.Hour), at("recent", time.Hour))
	creator := &fakeOperationCreator{operations: []Operation{{Action: OperationDelete, TargetID: "9"}, {Action: OperationAdd, Content: "ユーザーは寿司が好き"}}}
	hook := newMemorizeHook(t, creator, 1)
	hook.MemorizeOld(context.Background(), history)
	// 件数は反映できた操作だけを数える。
	if got, want := hook.waitNotice(t).TextRecord().Text, "（追加1件・更新0件・削除0件）"; !strings.Contains(got, want) {
		t.Fatalf("notice text = %q, want it to contain %q", got, want)
	}
	if got := historyIDs(history); !slices.Equal(got, []string{"recent"}) {
		t.Fatalf("history = %v", got)
	}
}

func TestMemorizeOldKeepsOldRecordsWhenHistoryFits(t *testing.T) {
	history := newTestHistory(t, at("a", 30*24*time.Hour), at("b", time.Hour))
	creator := &fakeOperationCreator{}
	// 対象がなければゴルーチンを起動せずに同期で返る。
	hook := newMemorizeHook(t, creator, 0)
	if got := hook.capacity.Snapshot().Last; got != nil {
		t.Fatalf("チェック前の測定 = %+v", got)
	}
	hook.MemorizeOld(context.Background(), history)
	records, pastCount, _ := history.ConversationSnapshot()
	want := conversation.HistoryReferenceBytes(records[:pastCount])
	if got := hook.capacity.Snapshot().Last; got == nil || got.Bytes != want || got.CheckedAt.IsZero() {
		t.Fatalf("上限内の測定 = %+v、期待 %d B と確認時刻", got, want)
	}
	if creator.called {
		t.Fatal("容量内の古い記録をメモリ化しました")
	}
	if got := historyIDs(history); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("history = %v, want [a b]", got)
	}
}

func TestSelectOldUsesDefaultByteLimit(t *testing.T) {
	creator := &fakeOperationCreator{}
	hook := newMemorizeHook(t, creator, 0)
	record := at("old", 30*24*time.Hour)
	overhead := conversation.HistoryBytes([]types.ConversationInput{record})
	{
		body := record.TextRecord()
		body.Text += strings.Repeat("a", 300_000-overhead)
		record.Record = body
	}
	if got := hook.selectOld([]types.ConversationInput{record}, conversation.HistoryReferenceBytes([]types.ConversationInput{record})); len(got) != 0 {
		t.Fatal("30万バイトちょうどの履歴をメモリ化しました")
	}
	{
		body := record.TextRecord()
		body.Text += "a"
		record.Record = body
	}
	if got := recordIDs(hook.selectOld([]types.ConversationInput{record}, conversation.HistoryReferenceBytes([]types.ConversationInput{record}))); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("30万バイトを超えた履歴の対象 = %v", got)
	}
}

func TestDefaultMemorizationArchivesWholeChunksDownToTarget(t *testing.T) {
	sized := func(id string, age time.Duration, total int) types.ConversationInput {
		record := at(id, age)
		overhead := conversation.HistoryBytes([]types.ConversationInput{record})
		{
			body := record.TextRecord()
			body.Text += strings.Repeat("x", total-overhead)
			record.Record = body
		}
		return record
	}
	// 先頭の塊だけでは10万バイトを超えるので、次の塊も丸ごと退避する。
	inputs := []types.ConversationInput{
		sized("old", 4*time.Hour, 200_000),
		sized("middle-1", 3*time.Hour, 60_000),
		sized("middle-2", 3*time.Hour-time.Minute, 40_001),
		sized("past", 2*time.Hour, 75_000),
		sized("current", time.Hour, 500_000),
	}
	history := newTestHistory(t, inputs...)
	creator := &fakeOperationCreator{}
	hook := newMemorizeHook(t, creator, 0)
	IdleAction{Hook: hook.CreatorHook, History: history, Wait: 30 * time.Minute}.Run(context.Background())
	hook.waitNotice(t)
	if got := recordIDs(creator.records); !slices.Equal(got, []string{"old", "middle-1", "middle-2"}) {
		t.Fatalf("抽出対象 = %v", got)
	}
	records, pastCount, _ := history.ConversationSnapshot()
	if got := conversation.HistoryBytes(records[:pastCount]); got != 75_000 {
		t.Fatalf("退避後の過去の履歴 = %d B、期待 75000 B", got)
	}
	if got := hook.capacity.Snapshot().Last; got == nil || got.Bytes != 75_000 || got.CheckedAt.IsZero() {
		t.Fatalf("退避後の測定 = %+v、期待 75000 B と確認時刻", got)
	}
	var originals []string
	if err := history.WalkOriginals(func(record types.ConversationInput) bool {
		originals = append(originals, record.ID)
		return true
	}); err != nil || !slices.Equal(originals, []string{"current", "past", "middle-2", "middle-1", "old"}) {
		t.Fatalf("退避後の原本 = %v、エラー = %v", originals, err)
	}
	if got := hook.selectOld(records[:pastCount], conversation.HistoryReferenceBytes(records[:pastCount])); len(got) != 0 {
		t.Fatalf("再び抽出する対象 = %v", recordIDs(got))
	}

}

func TestSplitChunksSplitsAtGapsOfThirtyMinutes(t *testing.T) {
	records := []types.ConversationInput{at("a1", 3*time.Hour), at("a2", 2*time.Hour+31*time.Minute), at("b1", 2*time.Hour), at("b2", time.Hour+31*time.Minute)}
	chunks := conversationhistory.SplitChunks(records)
	if len(chunks) != 2 || !slices.Equal(recordIDs(chunks[0]), []string{"a1", "a2"}) || !slices.Equal(recordIDs(chunks[1]), []string{"b1", "b2"}) {
		t.Fatalf("chunks = %v", chunks)
	}
}

func TestOldPhotoContributesOnlyItsReferenceToHistoryLimit(t *testing.T) {
	hook := newMemorizeHook(t, &fakeOperationCreator{}, 0)
	photo := at("old-photo", time.Hour)
	photo.Record = types.ConversationMediaRecord{MediaID: "c2b15519-607f-4a43-9e76-a90b2bff3567", MediaType: "image/png", SizeBytes: 600_000}
	text := at("old-text", time.Hour)
	records := []types.ConversationInput{photo, text}
	body := text.TextRecord()
	body.Text += strings.Repeat("a", 300_000-conversation.HistoryReferenceBytes(records))
	records[1].Record = body
	if got := hook.selectOld(records, conversation.HistoryReferenceBytes(records)); len(got) != 0 {
		t.Fatal("画像本体のサイズで上限を超えたと判定してはいけません")
	}
	body.Text += "a"
	records[1].Record = body
	if got := hook.selectOld(records, conversation.HistoryReferenceBytes(records)); len(got) != 2 || got[0].Record != photo.Record {
		t.Fatal("参照込みで上限を超えたら、抽出器には画像参照を保持した元の記録を渡します")
	}
}

func TestMemorizationUsesModelHistoryAndArchivesOriginals(t *testing.T) {
	old := at("old", 3*time.Hour)
	detail := at("detail", 3*time.Hour-time.Second)
	detail.Role = types.RoleTool
	detail.Title = "検索結果"
	detail.Record = types.ConversationRecord{Text: strings.Repeat("a", 10000)}
	detail.RetainTitleOnly = true
	current := at("current", time.Hour)
	history := newTestHistory(t, old, detail, current)
	model, past, _ := history.ModelConversationSnapshot()
	if past != 2 {
		t.Fatal(past)
	}
	modelBytes := conversation.HistoryReferenceBytes(model[:past])
	if fullBytes := conversation.HistoryReferenceBytes(history.Snapshot()[:past]); fullBytes <= modelBytes {
		t.Fatal(fullBytes, modelBytes)
	}
	creator := &fakeOperationCreator{}
	// 本文を除いた容量が上限内なら、DBの本文が大きくてもメモリ化を始めない。
	hook := newMemorizeHook(t, creator, modelBytes)
	hook.MemorizeOld(t.Context(), history)
	if got := hook.capacity.Snapshot().Last; got == nil || got.Bytes != modelBytes {
		t.Fatal(got, modelBytes)
	}
	if len(creator.records) != 0 {
		t.Fatal("不要なメモリ化")
	}
	// 上限を超えた場合も、抽出用LLMにだけ詳細を省き、退避した原本の本文は残す。
	creator = &fakeOperationCreator{}
	hook = newMemorizeHook(t, creator, modelBytes-1)
	hook.MemorizeOld(t.Context(), history)
	hook.waitNotice(t)
	if len(creator.records) != 2 || creator.records[1].ID != detail.ID || creator.records[1].TextRecord().Text != "" {
		t.Fatal(creator.records)
	}
	found := false
	if err := history.WalkOriginals(func(record types.ConversationInput) bool {
		if record.ID == detail.ID {
			found = record.TextRecord().Text == detail.TextRecord().Text
		}
		return true
	}); err != nil || !found {
		t.Fatal(err, found)
	}
}
