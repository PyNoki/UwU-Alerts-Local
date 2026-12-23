// All articles ship with the local dashboard. Keep search terms and profile
// data out of the markup. Only these built-in articles contain HTML.
function renderHelp(root,header,icon) {
  const topics=[
    {title:'Getting started',icon:'help',questions:[
      ['How do I set up my first undercut alert?',
        '<ol><li>Open the <a href="#watchlist">Watchlist</a>. Pick the world where you sell and enter your retainer names, one per line. Choose <strong>Continue</strong>.</li>'+
        '<li>Add an item. Search by English name or item ID and select a result.</li>'+
        '<li>Choose a quality, leave <strong>Alert me when a retainer is undercut</strong> checked and select <strong>Add to watchlist</strong>.</li></ol>'+
        '<p>One watch checks all your registered retainers on their own worlds. You can follow the results in the Watchlist and review notifications in <a href="#alerts">Alerts</a>.</p>',
        'setup start configure seller beginner how to use'],
      ['Do I need a game plugin, an account or an API key?',
        'Open <strong>UwUAlerts.exe</strong> on 64-bit Windows 10 or 11. The app starts a local dashboard in your browser and creates its own database. You can use it without a plugin, Discord account or API key. Internet access is needed for item searches and new market data.',
        'installation download requirements windows localhost sqlite dalamud login'],
      ['Can I shop for deals without a retainer?',
        'Yes. Open <a href="#snipes">Price snipe alerts</a> and choose <strong>Add snipe</strong>. Pick an item, a maximum price per unit, a minimum quantity and the markets to search. You can also watch an item you sell.',
        'buy purchase bargain'],
      ['Can I close the browser? How do I reopen or stop the app?',
        'Closing the tab leaves the scanner running. Use the pink cat icon in the Windows system tray and choose <strong>Open dashboard</strong>, or run the executable again. To stop monitoring, choose <strong>Quit UwU Alerts</strong> in the tray or <a href="#settings">Settings</a> → <strong>Stop app</strong>. Market checks pause while the PC sleeps or the app is closed.',
        'background exit offline restart launch taskbar']
    ]},
    {title:'Watchlist & retainers',icon:'watch',questions:[
      ['Why does my watch say “No listing seen”?',
        '<p>The latest market data has no matching listing from your registered retainers. Check three things first.</p>'+
        '<ol><li>In <a href="#retainers">Retainers</a>, check the seller name and world. Enter the name shown beside the listing in game.</li>'+
        '<li>Edit the watch with the pencil icon. Check the item and quality, or try <strong>Any quality</strong>.</li>'+
        '<li>Compare <strong>Last upload</strong> with the time you listed the item. Use the refresh icon on the <a href="#watchlist">Watchlist</a> to check again.</li></ol>'+
        '<p>A listing may be missing until another player shares new market data with Universalis. A missing listing alone does not confirm a sale.</p>',
        'missing listings selling sold detected detection spelling wrong world not found'],
      ['Do I have to add every item for every retainer?',
        'Add each item once. Use <a href="#retainers">Retainers</a> to register all of your sellers on the right worlds, including any alts. Names ignore capitalization and extra spaces. If you leave one out, the app can count it as a rival. Each world is compared separately.',
        'multiple characters self undercut alternate server own cheaper'],
      ['What counts as an undercut? When does it clear?',
        '<p>A rival must offer a strictly lower price per unit on the same world. Ties and your registered retainers are excluded. If you list at 100 and 120 gil and a rival lists at 110, only your 120-gil stack is undercut.</p>'+
        '<p>When the next verified update shows no cheaper rivals, the Watchlist clears the undercut automatically. Older notices stay in <a href="#alerts">Alerts</a> as history.</p>',
        'same price removed disappeared sold clear equal live'],
      ['How do I read “Your price” and “Ahead of you”?',
        'Expand the item and choose one of your stacks to see its gold price badge and every cheaper listing. Two stacks of 600 and 1,000 units from the same rival count as <strong>one retainer and 1,600 units</strong> ahead. The table shows each stack’s price and quantity. One player can own multiple retainers.',
        'best rival people in front queue how many sellers position quantity'],
      ['Does quality or minimum quantity affect undercuts?',
        '<strong>Any quality</strong> compares normal quality (NQ) and high quality (HQ) together. <strong>HQ only</strong> and <strong>NQ only</strong> filter both your listings and rival listings. The minimum quantity applies to price targets. A single cheaper unit can still undercut your stack.',
        'stack size filter'],
      ['How do I change, pause or remove a watch?',
        'On the <a href="#watchlist">Watchlist</a>, use the pencil to edit your rules or choose <strong>Remove</strong>. The pause button stops that watch across its worlds. Find it again under <strong>Paused</strong> and choose Resume. A separate price snipe for the same item keeps running.',
        'delete stop disable restart']
    ]},
    {title:'Price snipe alerts',icon:'ticket',questions:[
      ['Should I use a watchlist price target or a price snipe?',
        'Use <strong>Set a price target on my retainer worlds</strong> when editing a watch to shop where you already sell. Use <a href="#snipes">Price snipe alerts</a> to search other worlds or larger areas. Both rules can run for the same item, and both exclude your registered retainers’ listings.',
        'difference buying buy orders price notifications'],
      ['How do I target a world, data center or region?',
        'In <a href="#snipes">Add snipe</a>, pick <strong>World</strong>, <strong>Data center</strong> or <strong>Region</strong>. Select one or more locations in that mode. Use the search box to narrow the list, then <strong>Select shown</strong> to include the visible choices. Only the active mode is saved. Expand the saved snipe to see which worlds qualify.',
        'datacenter dc server scope location multiple'],
      ['How does “Combine quantities across matching stacks” work?',
        '<p>Say you want 1,500 units at 75 gil each or less. One world offers 600 at 73 gil and 1,000 at 74 gil.</p>'+
        '<ul><li><strong>On</strong> adds the stacks. The 1,600 available units meet your minimum.</li><li><strong>Off</strong> requires a single stack of at least 1,500. Neither one qualifies.</li></ul>'+
        '<p>Only stacks that meet the price and quality filters count. Quantities never combine across worlds.</p>',
        'combine combined total minimum units split stack bulk amount'],
      ['Why is the lowest price below my target without a match?',
        'The maximum is inclusive and applies per unit. Check the quality, minimum quantity and stack rule. A cheap stack of two units can be the lowest price while a stack of ten is the cheapest one that meets your minimum. Expand the snipe and check each world’s upload time and result.',
        'low quantity no match target met cheap price cap']
    ]},
    {title:'Notifications',icon:'bell',questions:[
      ['How do I change the sound, Windows toast or dashboard popup?',
        'Open <a href="#settings">Settings</a> → <strong>Local notifications</strong>. Choose your options separately for undercuts and price targets. The price settings also cover snipes. Preview a sound or use the test button for that alert type, then choose <strong>Save notifications</strong>. The default sound is Bubble hop. Windows toasts start off.',
        'audio volume chime mute silent desktop alarm preview'],
      ['Why didn’t I hear a sound or see a popup?',
        'Look in <a href="#alerts">Alerts</a> first. If the alert is there, check that the correct notification type is on, raise the app volume and test it in <a href="#settings">Settings</a>. Dashboard popups need a visible tab. For Windows toasts, run the app with its tray icon and check Windows notification permissions and Do Not Disturb. Local tests skip Discord.',
        'no notifications missing sound audio failed silent toast not working'],
      ['When do alerts repeat?',
        'You get a new undercut alert when a retainer is first undercut or the best rival price drops further. A price target must stop qualifying and then qualify again to alert you again. Editing market rules or resuming a paused watch can start a fresh comparison. Changing only the Discord channel keeps the comparison intact.',
        'duplicate cooldown spam repeated lower price'],
      ['Why did I get one notification for several matches?',
        'One price snipe can match several worlds. Each new match appears in <a href="#alerts">Alerts</a>. If the same snipe matched another world within the last minute, the app skips the extra sound, Windows toast and Discord message. The dashboard keeps the latest 200 alerts.',
        'group grouped multi world history limit']
    ]},
    {title:'Discord webhooks',icon:'chat',questions:[
      ['How do I connect and test a Discord channel?',
        '<ol><li>In Discord, go to <strong>Server Settings → Integrations → Webhooks</strong>. Create a webhook for a private channel and copy its URL.</li>'+
        '<li>In <a href="#settings">Settings</a> → <strong>Discord webhooks</strong>, choose <strong>Add webhook</strong>. Give it a name, paste the URL and choose the alert types.</li>'+
        '<li>Choose <strong>Save &amp; test</strong>, then confirm <strong>Send test message</strong>. For a saved channel, use <strong>Send test notification</strong>.</li></ol>'+
        '<p>Tests send one message to the selected channel, even when muted. Keep the URL private. Real alerts can include retainer names and prices.</p>',
        'webhook setup bot api key token link notification'],
      ['How do I choose a webhook for just one watch?',
        '<p>Open <a href="#settings">Settings</a> → <strong>Discord webhooks → Watchlist delivery</strong>. The default, <strong>Global</strong>, sends each watch to all channels that accept its alert type and hides the channel picker.</p>'+
        '<p>Choose <strong>Set up per watch → Open Watchlist</strong>. Add an item or edit it with the pencil, select a <strong>Discord webhook</strong> and save. The channel applies to all your retainer worlds for that item. Choose <strong>No Discord notification</strong> to keep that watch local.</p>',
        'where dropdown missing selector per-watch perwatch assign specific individual destination routing'],
      ['Why didn’t my webhook receive an alert?',
        '<p>Check the alert in <a href="#alerts">Alerts</a>, then open the destination in <a href="#settings">Settings</a>. Make sure its alert type is enabled. A test can succeed even when automatic alerts are muted.</p>'+
        '<p>In per-watch mode, check that the watch has a selected channel. Separate price snipes still go to all channels with <strong>Price alerts</strong> enabled. If a test fails, check the channel error and replace a deleted or invalid URL.</p>',
        'failed error muted missing message not working troubleshooting'],
      ['Can I mute, rename or remove a channel?',
        'Use the pencil beside the saved webhook. Leave the URL blank to keep it, or turn off both alert types to mute it. Switching to Global preserves your individual channel selections. Removing a webhook clears its assignments on this PC. Delete it in Discord too if its URL has been exposed.',
        'delete edit rotate replace disable secret']
    ]},
    {title:'Live feed & logs',icon:'signal',questions:[
      ['How quickly will I see a new undercut?',
        '<p>A matching Universalis update triggers a check of that item and world. The dashboard refreshes automatically. Someone must first upload the market data to Universalis, so there’s no guaranteed delay from the in-game change.</p>'+
        '<p>With a live connection, routine checks run about every 30 seconds for recently updated markets and every 60 seconds for quieter ones. Without the feed, they run about every 15 and 45 seconds respectively. Large lists, retries and rate limits can add time.</p>',
        'speed frequency interval delay refresh scan latency how often real time websocket'],
      ['Why is the last upload old when the live feed is connected?',
        '<strong>Last upload</strong> shows when Universalis received the data. <strong>Last checked</strong> shows when the app read it. A manual refresh checks for existing updates. It cannot force an in-game upload. In <a href="#logs">Runner logs</a>, a recent <strong>Socket heartbeat</strong> means the server replied. <strong>Watched market update</strong> changes only for subscribed items and worlds.',
        'stale prices incorrect outdated status heartbeat old last checked refresh lag'],
      ['What do “Scheduled checks” and “Reconnecting to feed” mean?',
        'The app can subscribe to 200 distinct item and world combinations. Ten items on two worlds use 20 combinations, regardless of the number of retainers. Above 200 the scanner uses scheduled checks for the full list. If the feed disconnects, scheduled checks continue while it tries to reconnect. An idle scanner has no active markets.',
        'polling disconnected offline scanner idle websocket limit'],
      ['Where can I see failures and export debug logs?',
        '<p>Choose <a href="#logs">View logs</a>. Select <strong>Failures and retries</strong> under Outcome. Narrow the results by activity, item, region, data center or world. A 429 response means the service asked the scanner to slow down. It retries automatically and keeps the last verified result while waiting.</p>'+
        '<p><strong>Pause view</strong> freezes the list while checks continue. <strong>Export JSON</strong> includes all matching records across pages. Up to 500 records survive restarts. Request counts reset on restart. Review prices, item names and locations before sharing.</p>',
        'request failed error support troubleshooting runner logs rate limited backoff download filter']
    ]},
    {title:'App & privacy',icon:'lock',questions:[
      ['Why can’t I find an item in search?',
        'Enter at least two characters of its English name or use its numeric item ID. Choose an item from the results. Search shows up to 20 marketable matches, so try a more specific name. Check your internet connection if the item lookup service is unavailable.',
        'missing item search xivapi id results marketable'],
      ['How many retainers, watches and webhooks can I add?',
        'A local profile supports up to 40 retainers, 100 watched items, 100 separate price snipes and 20 named Discord webhooks. A watch and a snipe for the same item on the same world share a market check.',
        'limit maximum capacity'],
      ['Where is my information stored? What leaves my PC?',
        '<p>The default profile lives in <code>%LOCALAPPDATA%\\UwU Alerts</code>. It contains the local SQLite database, alert history and recent checks. Keep that folder private. Windows protects saved webhook URLs for your user account.</p>'+
        '<p>Item searches go to XIVAPI. Market checks use item and world IDs on Universalis. GitHub supplies update checks and announcements. Discord receives alerts for the channels you enable. The dashboard runs locally, and other programs on the PC can access it.</p>',
        'data folder files local privacy database security password storage credentials'],
      ['How do I update the app or read announcements?',
        'Open <a href="#settings">Settings</a> → <strong>App updates</strong> and choose <strong>Check now</strong>. Startup checks are on by default. Open <a href="#inbox">Inbox</a> for announcements and release notes. When an update is available, follow its release link, quit the app, replace the executable and open it again. Your profile is stored separately.',
        'new version installation github messages automatic upgrades changelog']
    ]}
  ];
  const total=topics.reduce((n,t)=>n+t.questions.length,0);
  const filters=[{title:'All questions',icon:'info',count:total},...topics.map(t=>({...t,count:t.questions.length}))];
  root.innerHTML=header('Help & FAQ','Search the guide or browse by topic.',
    `<div class="field help-search">${icon('search')}<input type="search" id="help-search" aria-label="Search questions and answers" placeholder="Search questions and answers" autocomplete="off"></div>`)+
    `<div class="help-layout">
      <div class="help-sidebar">
        <div class="panel help-topics" role="group" aria-label="Browse by topic">
          ${filters.map((t,i)=>`<button type="button" data-topic="${i}">${icon(t.icon)}${t.title}<span aria-hidden="true">${t.count}</span></button>`).join('')}
        </div>
        <div class="field help-picker"><select aria-label="Browse by topic">
          ${filters.map((t,i)=>`<option value="${i}">${t.title} (${t.count})</option>`).join('')}
        </select>${icon('down')}</div>
      </div>
      <div class="help-main">
        <div class="help-overview"><span role="status" id="help-status"></span>
          <button type="button" class="link" id="help-expand">Expand all</button>
        </div>
        <div class="panel blank" id="help-empty" hidden>
          <h2>No matching questions</h2>
          <p>Try a shorter phrase or search for “webhook”, “undercut” or “sound”.</p>
          <button type="button" class="link" id="help-reset">Show all questions</button>
        </div>
        ${topics.map((t,i)=>`<section class="help-group" aria-labelledby="help-topic-${i}">
          <h2 id="help-topic-${i}">${icon(t.icon)}${t.title}</h2>
          <div class="panel">
            ${t.questions.map(([q,body],j)=>`<details${i===0&&j===0?' open':''}>
              <summary>${q}${icon('down')}</summary>
              <div class="help-answer">${body.startsWith('<p>')||body.startsWith('<ol>')?body:'<p>'+body+'</p>'}</div>
            </details>`).join('')}
          </div></section>`).join('')}
        <div class="help-support panel"><div><h2>Still need help?</h2><p>Ask in Discord or report an issue on GitHub.</p></div>
          <button type="button" class="secondary" data-act="feedback">${icon('chat')}Send feedback</button>
        </div>
      </div>
    </div>`;

  const search=root.querySelector('#help-search');
  const picker=root.querySelector('.help-picker select');
  const buttons=Array.from(root.querySelectorAll('[data-topic]'));
  const expand=root.querySelector('#help-expand');
  const normalize=s=>s.toLowerCase().replace(/[’']/g,'').replace(/[^a-z0-9]+/g,' ').trim();
  const filler=new Set('a an are can do does for how i is it my the to what when where why'.split(' '));
  const rows=[];
  const groups=Array.from(root.querySelectorAll('.help-group'));
  groups.forEach((group,i)=>{
    group.querySelectorAll('details').forEach((el,j)=>{
      const text=' '+normalize([topics[i].title,el.textContent,topics[i].questions[j][2]].join(' '));
      rows.push({el,topic:i+1,text});
    });
  });
  let topic=0;
  function updateExpand(){
    const collapsed=rows.some(({el})=>!el.hidden&&!el.open);
    expand.textContent=collapsed?'Expand all':'Collapse all';
  }
  function filter(){
    const query=normalize(search.value);
    const words=query.split(' ').filter(word=>word && !filler.has(word));
    // Prefer the phrase when it appears in the guide. Otherwise match each
    // keyword from the beginning of a word, in any order.
    const phrase=query.includes(' ') && rows.some(row=>row.text.includes(' '+query));
    let found=0;
    for(const row of rows) {
      const match=(!topic||topic===row.topic) && (phrase ? row.text.includes(' '+query) :
        words.every(word=>row.text.includes(' '+word)));
      row.el.hidden=!match;
      if(match) found++;
    }
    for(const group of groups) group.hidden=!group.querySelector('details:not([hidden])');
    buttons.forEach((btn,i)=>btn.setAttribute('aria-pressed',String(i===topic)));
    picker.value=String(topic);
    root.querySelector('#help-empty').hidden=found!==0;
    root.querySelector('#help-status').textContent=found+(found===1?' question':' questions')+(query?' found':'');
    expand.hidden=!found;
    updateExpand();
  }
  function chooseTopic(i) {
    topic=i;
    search.value='';
    filter();
    if(root.getBoundingClientRect().top<0) root.scrollIntoView({block:'start'});
  }
  buttons.forEach((btn,i)=>btn.addEventListener('click',()=>chooseTopic(i)));
  picker.addEventListener('change',()=>chooseTopic(Number(picker.value)));
  search.addEventListener('input',()=>{topic=0;filter();});
  root.querySelector('#help-reset').addEventListener('click',()=>{chooseTopic(0);search.focus();});
  root.querySelector('.help-main').addEventListener('toggle',updateExpand,true);
  expand.addEventListener('click',()=>{
    const open=rows.some(({el})=>!el.hidden&&!el.open);
    for(const {el} of rows) if(!el.hidden) el.open=open;
    updateExpand();
  });
  filter();
}
