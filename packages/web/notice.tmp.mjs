import fs from "node:fs"
const n = {
ar:"هذه الصفحة غير مترجمة بعد. يتم عرض النسخة الإنجليزية.",
bs:"Ova stranica još nije prevedena. Prikazuje se engleska verzija.",
da:"Denne side er endnu ikke oversat. Den engelske version vises.",
de:"Diese Seite ist noch nicht übersetzt. Es wird die englische Version angezeigt.",
es:"Esta página aún no está traducida. Se muestra la versión en inglés.",
fr:"Cette page n’est pas encore traduite. La version anglaise est affichée.",
it:"Questa pagina non è ancora tradotta. Viene mostrata la versione inglese.",
ja:"このページはまだ翻訳されていません。英語版を表示しています。",
ko:"이 페이지는 아직 번역되지 않았습니다. 영어 버전을 표시합니다.",
nb:"Denne siden er ikke oversatt ennå. Den engelske versjonen vises.",
pl:"Ta strona nie została jeszcze przetłumaczona. Wyświetlana jest wersja angielska.",
"pt-BR":"Esta página ainda não foi traduzida. Exibindo a versão em inglês.",
ru:"Эта страница ещё не переведена. Показана английская версия.",
th:"หน้านี้ยังไม่ได้แปล กำลังแสดงเวอร์ชันภาษาอังกฤษ",
tr:"Bu sayfa henüz çevrilmedi. İngilizce sürüm gösteriliyor.",
uk:"Цю сторінку ще не перекладено. Показано англійську версію.",
"zh-CN":"此页面尚未翻译。正在显示英文版本。",
"zh-TW":"此頁面尚未翻譯。目前顯示英文版本。",
}
const dir = "src/content/i18n/"
for (const [k,v] of Object.entries(n)) {
  const f=`${dir}${k}.json`; const raw=fs.readFileSync(f,"utf8"); const j=JSON.parse(raw)
  j["i18n.untranslatedContent"]=v
  fs.writeFileSync(f,JSON.stringify(j,null,2)+(raw.endsWith("\n")?"\n":""))
}
