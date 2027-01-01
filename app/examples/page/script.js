const $ = id => document.getElementById(id);
const say = text => { $('said').textContent = text; };

$('order').addEventListener('submit', e => {
    e.preventDefault();
    const all = Object.fromEntries(new FormData(e.target));
    say(`Ordered: ${JSON.stringify(all)}`);
});
$('order').kind.addEventListener('change', e => say(`Kind: ${e.target.value}`));
$('copy').addEventListener('click', () => navigator.clipboard.writeText('copied from the page').then(() => { $('copied').textContent = 'Copied'; }));
$('ask').addEventListener('click', () => say(confirm('Do you really want a cake?') ? 'Yes, a cake' : 'No cake'));
$('hang').addEventListener('click', () => { for (;;); });
$('card').addEventListener('dragstart', e => e.dataTransfer.setData('text/plain', 'card'));
$('shelf').addEventListener('dragover', e => e.preventDefault());
$('shelf').addEventListener('drop', e => { e.preventDefault(); $('shelf').append($('card')); });

$('long').innerHTML = Array.from({ length: 60 }, (_, i) => `<li>Line ${i + 1} of a list that is long enough to scroll`).join('');
const c = $('round').getContext('2d');
c.fillStyle = '#e08a3c';
c.arc(60, 60, 50, 0, 7);
c.fill();
// Without a click neither of these may open anything.
window.open('https://example.com/by-itself');
location.href = 'https://example.com/by-itself-too';
