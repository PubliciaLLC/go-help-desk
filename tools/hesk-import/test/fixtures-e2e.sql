-- Extra rows for the live (E2E) run only. Load AFTER fixtures.sql. The offline test does not load this file,
-- so check-offline.php expectations are unchanged.
SET NAMES utf8mb4;
USE hesk;

-- T11: UTF-8 everywhere, HTML in the message (list, bold, link, entities, an escaped script tag), a guest with
-- no account, an oversize reply (truncation of a reply), and a note with UTF-8.
INSERT INTO hesk_tickets (id, trackid, u_name, u_email, category, priority, subject, message, dt, lastchange,
  closedat, status, owner, openedby, time_worked, archive, locked, attachments, merged, history, due_date,
  custom1, custom2, custom3) VALUES
(11, 'UTF-8CH-0011', 'Žan Škofič', 'zan@x.test', 4, 1, 'Čaj in kava: naročilo €5 – 日本語',
  '<p>Pozdravljeni,</p><p><b>Prosim</b> za pomoč.</p><ul><li>prvi č š ž</li><li>drugi &amp; tretji</li></ul>Povezava: <a href="https://example.test/p?a=1&amp;b=2">klikni tukaj</a><br />Koda: &lt;script&gt;alert(1)&lt;/script&gt;<br />Cena: 5 € &ndash; hvala',
  '2019-04-01 08:00:00', '2019-04-02 09:00:00', NULL, 2, 4, 0, '00:00:00', '0', '0', NULL, NULL,
  'Odprto<br />Dodeljeno', NULL, 'ASSET-ČŽ', NULL, NULL);

INSERT INTO hesk_replies (id, replyto, message, dt, attachments, staffid, customer_id, rating) VALUES
  (4800, 11, 'Odgovor z <i>HTML</i> in črkami šđčćž.<br />Druga vrstica.', '2019-04-01 09:00:00', NULL, 4, NULL, NULL),
  (4801, 11, CONCAT(REPEAT('Dolga vrstica z besedilom in znaki č š ž &amp; več.<br />', 1100), 'konec'), '2019-04-01 10:00:00', NULL, 0, NULL, NULL);

INSERT INTO hesk_notes (id, ticket, who, dt, message, attachments) VALUES
  (91, 11, 4, '2019-04-01 11:00:00', 'Opomba: preverjeno ✓ (č, š, ž)', NULL);
