# ZIPを全展開せずに画像を見る：ZipScopeの部分読み込みと先読み設計

## はじめに

画像をまとめたZIPを確認するとき、毎回フォルダへ展開すると待ち時間と展開先の容量が必要になります。大量のZIPから中身を探す場合、必要な画像だけを読みたい場面もあります。

この記事では、Windows向け画像ビューア[ZipScope](https://github.com/tonbiattack/zip-scope)を例に、ZIPのインデックス、画像の部分読み込み、先読みとキャッシュの仕組みを説明します。閲覧時は画像を展開先フォルダに書き出しませんが、アプリには明示操作によるZIPの移動・名前変更・ごみ箱移動もあります。閲覧と整理操作は分けて考えます。

対象はコミット[`e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2`](https://github.com/tonbiattack/zip-scope/tree/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2)です。数値や挙動はこの時点の実装・記録に限ります。

## 一覧と画像の読み込みを分ける

ZipScopeはGoとWails v2、Vue 3とTypeScriptで構成され、メタデータやサムネイルの管理にSQLiteを使います。[Goの依存関係](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/go.mod#L1-L10)と[フロントエンドの構成](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/frontend/package.json#L6-L25)に実装が記録されています。技術選定の経緯は、今回確認した資料からは特定できませんでした。

```mermaid
flowchart LR
  UI[Vue画面] -->|一覧取得| App[Goアプリ]
  App --> Index[ZIP中央ディレクトリ]
  UI -->|画像ID| Handler[Wails画像ハンドラー]
  Handler --> Cache[メモリ・ディスクキャッシュ]
  Cache -->|未取得| Reader[必要なエントリを読む]
  Reader --> Thumb[画像検証・サムネイル生成]
  Thumb --> Handler
  UI -->|選択変更| Scheduler[優先度付き先読み]
  Scheduler --> Cache
```

[アーカイブを開く処理](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader.go#L248-L276)は、ZIPの中央ディレクトリから画像や入れ子アーカイブの情報を集めます。この段階では各エントリの本文を展開しません。ファイルは読み取り専用で開き、一覧を作った後に閉じます。

画像の順序は名前の自然順で、同名エントリの区別には中央ディレクトリ上の番号を使います。名前だけをキーにしないため、同名があるZIPでも個別に参照できます。実際に画像が必要になったときにZIPを開き直して該当エントリを読みます。

## 画像一枚ごとに上限を設ける

画像を読む際は、展開後のサイズと画像の画素数を別々に制限します。[既定値](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader.go#L28-L57)は、1エントリ128 MiB、画像4,000万画素、インデックス対象10万件です。画像以外も含むZIP全体の要素数に対する完全なメモリ上限を意味するわけではありません。ZIPを開いた後、画像または入れ子ZIPとして収集する件数に上限を適用します。

次は[読み取り部分](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader.go#L486-L518)の抜粋です。ヘッダーに記録された展開サイズを確認した後、読み取りも上限より1バイト多いところまでに制限します。

```go
limit := a.limits.MaxEntryBytes
buf, err := io.ReadAll(io.LimitReader(rc, limit+1))
if err != nil {
    return nil, entryErr(f.Name, classifyReadError(err))
}
if int64(len(buf)) > limit {
    return nil, entryErr(f.Name, ErrTooLarge)
}
```

この後、画像のヘッダーを読み、画素数が上限以内かを確認してからサムネイル用の完全デコードを行います。元画像の表示では、バイト列の形式とヘッダーを確認し、そのままWebViewへ渡します。ZIPエントリ名を展開先パスとして使わないため、閲覧のために名前どおりのファイルを作る処理はありません。

入れ子のZIP / CBZは[最大2階層](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/app/nested.go#L12-L15)まで扱います。内側のZIPはメモリへ読み込んで開くため、ディスクへの全展開を避けてもメモリは使います。内側に対する移動・名前変更・削除はできません。

## 外部変更とキャッシュを区別する

ZIPを開いてから読み直す間にファイルが置き換わることがあります。読み取り時は、保存していたエントリ番号の名前・CRC32・展開後サイズを確認し、違えば古い番号のまま読みません。[ReadEntry](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader.go#L395-L428)のチェックです。

また、[変更判定](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader.go#L459-L484)はサイズと更新時刻を確認し、両方が同じ場合も中央ディレクトリ由来の指紋を比較します。バックエンドへ画像要求が届き、そこで変更を検出した場合、アプリは再インデックスして自分のメモリキャッシュを消去します。一方、WebView側の応答にはキャッシュ期間が設定されており、そのキャッシュから表示される場合はバックエンドの検査が呼ばれない可能性があります。表示更新がいつ反映されるかは実環境での確認が必要です。

指紋はエントリ名・CRC32・サイズなどから作るもので、アーカイブ全体の内容を暗号学的に検証するものではありません。同じメタデータに見えるすべての変更を必ず検出する保証はありません。ファイルを完全に読み直すたびに安全性を確認する方式と比べ、一覧やキャッシュを利用する設計にはこの境界があります。

サムネイルのキーにはアーカイブ指紋、エントリ番号、CRC32、サイズ、表示幅、生成バージョンを含めます。表示幅は[段階的なサイズ](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/thumb/thumb.go#L20-L62)に切り上げ、最大1024ピクセルに丸めます。これによりスライダーの1ピクセルごとに別のキャッシュを作らずに済みます。ディスクのキャッシュは画像の形式とヘッダーを確認し、使えなければ再生成します。これは完全デコードによる整合性検査ではありません。

## 先読みの優先度と世代を管理する

[先読みスケジューラー](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/prefetch/scheduler.go#L20-L49)には、選択画像・表示領域・隣接画像・隣接ZIPの代表画像の優先度が定義されています。画面コードでは選択画像や隣接画像などの先読みを呼び出しますが、隣接ZIPの代表画像の先読み呼び出しは今回確認できていません。同じキーかつ同じ世代の処理が待機中または実行中なら、結果を待つ側をまとめます。

一覧での画像選択やアーカイブ読み込み時には世代を進め、待機中の古い先読みを捨てます。ビューア内のページ移動では世代を進めず、隣接画像などの先読みを投入します。既に実行中の処理は直ちに止まるわけではなく、スケジューラーは完了後の古いジョブのコールバックを通知しません。対話要求を示す`Sticky`は別扱いです。現在の先読み処理はコールバックなしで`Thumbnail`などを呼び、処理中にキャッシュへ保存するため、世代の切り替えだけで実行中の読み込みやキャッシュ書き込みまで取り消すわけではありません。同じキーが新しい世代で要求された場合のスケジューラーの扱いは、[並行テスト](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/prefetch/epoch_test.go#L12-L70)で確認しています。

メモリキャッシュはバイト数を基準に古い項目を追い出すLRUです。デコード処理にも[見積もりに基づく同時実行量の制御](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/app/images.go#L280-L305)があります。ただし見積もりは展開後の画像バイト数の1.5倍以上を使うもので、実際のデコード済み画素バッファのサイズを厳密に計測するものではありません。上限を超える見積もりは単独で実行できる扱いなので、プロセス全体の使用メモリをその値以下に保証する仕組みではありません。

## 画面への画像配信とExplorer統合

WebViewからの画像要求には、ファイルパスや外部URLではなく、アプリ内のアーカイブID・エントリ番号を含む識別子を使います。[ハンドラー](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/app/handler.go#L20-L53)は形式を検証してから、開いているアーカイブを参照します。画像形式はバイト列とヘッダーで確認しますが、この仕組みだけで画像デコーダーのすべての脆弱性を防げるわけではありません。

Explorer統合には別のCOM DLLがあり、サムネイルやプレビューを扱います。通常版のプレビューは既定で無効で、アプリ本体とは別の実装・上限を持ちます。MSIX版はマニフェストにハンドラーが宣言されており、実機での有効状態は今回確認していません。[設計メモ](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/docs/PREVIEW-PANE.md#L23-L60)によると、プレビューの処理はUIスレッドで行います。実装は可視行付近を対象とし、画面外の追加行も含めてデコードを試みます。対象件数などを絞っても、重い処理でUIが必ず応答し続ける保証ではありません。今回の確認ではExplorerへの登録や実機操作を行っていません。

## 性能とテストの範囲

[性能記録](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/docs/PERFORMANCE.md#L6-L52)には、Windows 11、SSD、20論理コア、合成ZIP 1,000個、各20枚、30回の測定があります。未キャッシュの初回サムネイルはp95 463 msと記録されています。合成画像は1200×900ピクセル、JPEG品質85です。[ベンチマーク](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/cmd/zipscope-bench/main.go#L147-L171)では、各回アプリのキャッシュを消して再インデックスした後、192ピクセルのサムネイルを得るGoの`Thumbnail`呼び出しを測定します。キャッシュ消去や事前インデックスは計測区間に含まず、OSのファイルキャッシュ状態も未確認です。実写真やHDDの速度を保証するものではなく、ブラウザーの描画完了時間でもありません。

[読取テスト](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/reader_test.go)と[変更検出テスト](https://github.com/tonbiattack/zip-scope/blob/e0b6ffdf03949c2b32bfdb100a8ba372ac8cf4d2/internal/archive/changed_test.go)は、画像順序や置き換えなどを検証します。テストが成功しても、実際のすべてのZIPやデコーダー、Explorer統合の挙動を網羅するわけではありません。

## まとめ

ZipScopeは、一覧に必要な情報と、実際に表示する画像の読み込みを分けています。サイズ・画素数の制限、変更検出、優先度付き先読み、キャッシュを組み合わせ、全展開せずに画像を確認する構成です。

キャッシュの指紋、メモリ使用量の見積もり、Explorer側の処理にはそれぞれ限界があります。記録された測定条件と、実際に扱う画像・ストレージの条件を分けて判断する必要があります。
