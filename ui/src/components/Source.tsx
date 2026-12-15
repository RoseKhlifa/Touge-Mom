import { Icon, type IconName } from '../icons';

/**
 * Where each level's answer comes from, in order. The students who first get
 * the program ask this before anything else, so it is told the same way
 * wherever a model key is asked for.
 */
const steps: [IconName, string, string][] = [
  ['cloud', '先查云端题库', '同学们做对过的答案都在这里，有就直接用，不花钱。'],
  ['sparkle', '题库没有，再请 AI 做', '用你自己的模型 key 让 AI 写答案，按用量扣钱；没填 key 的关先放着。'],
  ['archive', '评测结果存进题库', '交给头歌评测过的答案匿名存进题库，下一个同学就不用再花钱。'],
];

/** The three steps as cards, for the sign-in page. */
export function SourceCards() {
  return (
    <div className="how">
      {steps.map(([icon, title, line]) => <div key={title}><Icon name={icon} /><span><b>{title}</b><span>{line}</span></span></div>)}
    </div>
  );
}

/** The three steps as a numbered list, for cards, settings and help. */
export function SourceList() {
  return (
    <ol className="src">
      {steps.map(([, title, line], index) => <li key={title}><span className="src-n">{index + 1}</span><span><b>{title}</b>：{line}</span></li>)}
    </ol>
  );
}
