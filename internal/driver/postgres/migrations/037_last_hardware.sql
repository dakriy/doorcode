-- A door keeps the hardware id of the controller it last had, and when
-- that hardware became its controller, after the controller is taken off
-- it. Both are null for a door no controller has enrolled as.
--
-- A door with a controller takes its hardware id. It became the door's
-- controller when the door was issued the newest of its credentials that
-- was issued after every earlier one had stopped working, which is what
-- approval does; a rotation is issued while the credential before it
-- still works. A door without such a credential takes the time its
-- controller was last seen.
alter table doors
	add column last_hardware_id text,
	add column last_hardware_at timestamptz;

update doors set last_hardware_id = c.hardware_id, last_hardware_at = coalesce((
		select max(k.issued_at) from door_credentials k
		where k.door_id = c.door_id and not exists (
			select 1 from door_credentials e
			where e.door_id = k.door_id and e.id < k.id and (e.revoked_at is null or e.revoked_at > k.issued_at))
	), c.last_seen_at)
from door_controllers c
where c.door_id = doors.id;
