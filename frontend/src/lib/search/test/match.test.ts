import { installCjk } from '../cjk';
import * as tables from '../cjkData';
import { editDistance, findSE, fold, highlight, newScoreCtx, parseQuery, prepare, score, type DocInput } from '../match';

/* The search matcher's tests: `node src/lib/search/test/run.mjs` (frontend/). */

let failures = 0;
let passes = 0;
function check(name: string, ok: boolean, detail = '') {
  if (ok) passes++;
  else {
    failures++;
    console.log(`FAIL ${name}${detail ? `: ${detail}` : ''}`);
  }
}
function eq<T>(name: string, got: T, want: T) {
  const a = JSON.stringify(got);
  const b = JSON.stringify(want);
  check(name, a === b, `got ${a}, want ${b}`);
}

const title = (t: string, extra: Partial<DocInput> = {}): DocInput => ({ fields: [{ text: t, w: 1, py: true, fuzzy: true }], ...extra });
const hits = (q: string, d: DocInput) => score(prepare(d), parseQuery(q)) > 0;

export function run(): number {
  installCjk(tables);

  // Folding
  eq('fold full-width', fold('ＡＢＣ１２３'), 'abc123');
  eq('fold accents', fold('Amélie Poulain'), 'amelie poulain');
  eq('fold traditional', fold('星際穿越'), '星际穿越');
  eq('fold release name', fold('Dune.Part.Two.2024.2160p'), 'dune part two 2024 2160p');
  eq('fold apostrophe', fold("Schindler's List"), 'schindlers list');
  eq('fold punctuation', fold('沙丘：第二部'), '沙丘 第二部');
  eq('fold roman numeral', fold('Ⅱ'), 'ii');

  // Pinyin
  const xj = title('星际穿越');
  check('pinyin initials xjcy', hits('xjcy', xj));
  check('pinyin full', hits('xingjichuanyue', xj));
  check('pinyin mixed', hits('xingjcy', xj));
  check('pinyin run inside', hits('cy', xj));
  check('pinyin prefix run', hits('xjc', xj));
  check('pinyin single letter is not enough', !hits('x', xj));
  check('pinyin wrong letters', !hits('xjcz', xj));
  check('pinyin upper case', hits('XJCY', xj));
  check('polyphone 长安 changan', hits('changan', title('长安十二时辰')));
  check('polyphone 长安 initials', hits('casesc', title('长安十二时辰')));
  check('polyphone 重庆', hits('chongqing', title('重庆森林')));
  check('pinyin with digits', hits('sq2', title('沙丘2')));
  check('pinyin on traditional doc', hits('hkrw', title('駭客任務')));

  // Simplified / Traditional both ways
  check('traditional query, simplified doc', hits('星際穿越', xj));
  check('simplified query, traditional doc', hits('骇客任务', title('駭客任務')));
  check('mixed script', hits('後天', title('后天')));

  // Width and case
  check('full-width query', hits('ＤＵＮＥ', title('Dune')));
  check('case', hits('dUnE', title('DUNE')));

  // Years
  const dune2 = title('沙丘2', { year: 2024 });
  check('year term with title', hits('沙丘 2024', dune2));
  check('year term mismatch', !hits('沙丘 2021', dune2));
  check('year only', hits('2024', dune2));
  check('year in a file name', hits('dune 2021', { fields: [{ text: 'Dune.2021.2160p.mkv', w: 1 }] }));
  check('title that is a number stays text', hits('2049', title('银翼杀手2049', { year: 2017 })));

  // Seasons and episodes
  const ep = { fields: [{ text: 'Breaking.Bad.S02E04.1080p.BluRay.mkv', w: 1, fuzzy: true }], parseSE: true };
  check('s02e04', hits('s02e04', ep));
  check('s02e05 is another episode', !hits('s02e05', ep));
  check('title + s02e04', hits('breaking bad s02e04', ep));
  check('S2E4 short', hits('S2E4', ep));
  check('2x04', hits('2x04', ep));
  check('第2季第4集', hits('第2季第4集', ep));
  check('第二季', hits('第二季', ep));
  check('season only', hits('bad s02', ep));
  check('episode only', hits('e04', ep));
  eq('findSE chinese', findSE(fold('沙丘 第二季 第十二集')).episode, 12);
  const ctx = { fields: [{ text: '无间道', w: 1 }, { text: '绝命毒师', w: 0.5, ctx: true }], season: 1, episode: 3 };
  check('show title counts with an episode term', hits('绝命毒师 s01e03', ctx));
  check('show title alone does not list episodes', !hits('绝命毒师', ctx));

  // Typos in Latin words
  check('typo interstelar', hits('interstelar', title('Interstellar')));
  check('typo intersteller', hits('intersteller', title('Interstellar')));
  check('typo godfater', hits('godfater', title('The Godfather')));
  check('typo matrx', hits('matrx', title('The Matrix')));
  check('typo swap', hits('incpetion', title('Inception')));
  check('typo prefix', hits('interstl', title('Interstellar')));
  check('too far', !hits('zzzzzz', title('Interstellar')));
  check('short words are exact', !hits('dino', title('Dune')));
  eq('edit distance', editDistance('kitten', 'sitting', 3), 3);

  // Short Latin terms only at word starts
  check('an not in planet', !hits('an', title('Planet Earth')));
  check('an at a word start', hits('an', title('An American Tail')));

  // Several fields: cast and directors
  const film: DocInput = {
    fields: [
      { text: '星际穿越', w: 1, py: true },
      { text: 'Interstellar', w: 0.85, fuzzy: true },
      { text: 'Christopher Nolan', w: 0.6, fuzzy: true },
      { text: '马修·麦康纳', w: 0.6, py: true },
    ],
    year: 2014,
  };
  check('director', hits('nolan', film));
  check('cast in chinese', hits('麦康纳', film));
  check('cast pinyin', hits('mkn', film));
  check('all terms must match', !hits('nolan 2015', film));
  check('terms across fields', hits('interstellar nolan 2014', film));

  // Ranking
  const exact = score(prepare(title('Dune')), parseQuery('dune'));
  const longer = score(prepare(title('Dune: Part Two')), parseQuery('dune'));
  const path = score(prepare({ fields: [{ text: 'x', w: 1 }, { text: '/movies/dune/x.mkv', w: 0.3 }] }), parseQuery('dune'));
  check('exact title ranks first', exact > longer && longer > path, `${exact} ${longer} ${path}`);
  const sub = score(prepare(title('星际穿越')), parseQuery('星际'));
  const py = score(prepare(title('星际穿越')), parseQuery('xj'));
  check('characters rank over pinyin', sub > py, `${sub} ${py}`);

  // Highlighting
  eq('highlight pinyin', highlight('星際穿越 Interstellar', parseQuery('xjcy')), [[0, 4]]);
  eq('highlight substring', highlight('Interstellar', parseQuery('inter')), [[0, 5]]);
  eq('highlight full-width source', highlight('ＤＵＮＥ', parseQuery('dune')), [[0, 4]]);
  eq('highlight two terms', highlight('Dune Part Two', parseQuery('two dune')), [[0, 4], [10, 13]]);
  eq('highlight year', highlight('Dune (2021)', parseQuery('2021')), [[6, 10]]);
  eq('highlight episode marker', highlight('Severance.S02E04.2160p.mkv', parseQuery('severance s02e04')), [[0, 9], [10, 16]]);
  eq('highlight chinese episode', highlight('沙丘 第4集', parseQuery('第4集')), [[3, 6]]);
  eq('highlight typo word', highlight('The Godfather', parseQuery('godfater')), [[4, 13]]);

  // Speed: 30 000 file names and titles
  const words = ['dune', 'interstellar', 'matrix', 'breaking', 'bad', 'house', 'dragon', 'planet', 'earth', 'blade', 'runner', 'arrival', 'sicario', 'heat'];
  const cjk = ['星际穿越', '沙丘', '三体', '流浪地球', '让子弹飞', '霸王别姬', '活着', '无间道', '重庆森林', '花样年华'];
  const docs = [];
  let seed = 7;
  const rnd = (n: number) => {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    return (seed >>> 8) % n;
  };
  for (let i = 0; i < 30000; i++) {
    const name = `${words[rnd(words.length)]}.${words[rnd(words.length)]}.${cjk[rnd(cjk.length)]}.S0${rnd(9)}E${10 + rnd(80)}.${2000 + rnd(25)}.2160p.mkv`;
    docs.push(prepare({ fields: [{ text: name, w: 1, py: true, fuzzy: true }, { text: `/share/media/${words[rnd(words.length)]}`, w: 0.3 }], parseSE: true }));
  }
  for (const q of ['星际', 'xjcy', 'interstelar', 'dune 2024', 's02e14', 'breaking bad s03e20', 'zzzz']) {
    const pq = parseQuery(q);
    const memo = newScoreCtx();
    const t0 = performance.now();
    let n = 0;
    for (const d of docs) if (score(d, pq, memo) > 0) n++;
    const ms = performance.now() - t0;
    check(`speed "${q}" under 50 ms`, ms < 50, `${ms.toFixed(1)} ms`);
    console.log(`  "${q}": ${n} hits in ${ms.toFixed(1)} ms over ${docs.length} docs`);
  }

  console.log(`${passes} passed, ${failures} failed`);
  return failures;
}
