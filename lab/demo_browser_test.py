import subprocess
import tempfile
from pathlib import Path

TEST = """
<script>
(async () => {
  const query = selector => document.querySelector(selector);
  const data = JSON.parse(query('#reports').textContent);
  for (const [key, report] of Object.entries(data)) {
    for (const [i, name] of ['claim', 'schema', 'startup'].entries()) {
      query('input[name=' + name + '][value="' + key[i] + '"]').click();
    }
    for (const mode of ['exit', 'strict']) {
      const strict = query('[name=strict]');
      if (strict.checked !== (mode === 'strict')) strict.click();
      if (query('#exit').textContent !== 'exit ' + report[mode]) throw Error(key);
      const rows = document.querySelectorAll('.row');
      if (rows.length !== 8) throw Error('Incomplete report');
      for (const row of rows) {
        const [name, verdict, reason] = Array.from(row.children, node => node.textContent);
        const expected = report.checks[name];
        if (verdict !== expected[0] || reason !== expected[1]) throw Error(key + name);
      }
      const findings = document.querySelectorAll('article p');
      if (findings.length !== 4 || [...findings].some(p => !p.textContent)) throw Error(key);
    }
  }
  query('#resolve').click();
  if (query('#exit').textContent !== 'exit 2') throw Error('Strict mode');
  query('[name=strict]').click();
  if (query('#exit').textContent !== 'exit 0') throw Error('Default mode');
  query('[type=reset]').click();
  await Promise.resolve();
  if (query('#exit').textContent !== 'exit 1' || !query('#checks').textContent.includes('ROLLBACK_SCHEMA_MISSING'))
    throw Error('Reset');
  document.body.dataset.test = 'passed';
})().catch(error => { document.body.dataset.error = error.message; });
</script>
"""

source = (Path(__file__).resolve().parent.parent / "docs/demo.html").read_text()
with tempfile.TemporaryDirectory() as temp:
    page = Path(temp) / "test.html"
    page.write_text(source.replace("</body>", TEST + "</body>"))
    dom = subprocess.check_output(["google-chrome", "--headless", "--disable-background-networking",
                                   "--no-first-run", "--user-data-dir=" + temp + "/profile",
                                   "--dump-dom", page.as_uri()], timeout=45, text=True)
    if '<body data-test="passed">' not in dom:
        raise ValueError("Browser check failed " + dom.split("<body", 1)[-1][:100])
    print("Exercised all demo choices, enforcement modes and reset in Chrome")
