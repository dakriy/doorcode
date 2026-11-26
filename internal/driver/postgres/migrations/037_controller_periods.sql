-- Each period in which a hardware id was the controller of a door: when it
-- became the door's controller, and when it stopped being it, null while
-- it still is. A door and a hardware id each have at most one period that
-- has not ended. Periods stay when a door's credentials are revoked, its
-- controller is taken off it, or it is deleted, and go only with the door.
create table door_controller_periods (
	id bigint generated always as identity primary key,
	door_id bigint not null references doors (id) on delete cascade,
	hardware_id text not null,
	started_at timestamptz not null,
	ended_at timestamptz
);

create unique index door_controller_periods_current_door on door_controller_periods (door_id) where ended_at is null;
create unique index door_controller_periods_current_hardware on door_controller_periods (hardware_id) where ended_at is null;
create index door_controller_periods_hardware on door_controller_periods (hardware_id, started_at desc, id desc);

-- Each current controller has a period that has not ended. It became the
-- door's controller when the door was issued the newest of its credentials
-- that was issued after every earlier one had stopped working, which is
-- what approval does; a rotation is issued while the credential before it
-- still works. A door without such a credential takes the time its
-- controller was last seen.
insert into door_controller_periods (door_id, hardware_id, started_at)
select c.door_id, c.hardware_id, coalesce((
		select max(k.issued_at) from door_credentials k
		where k.door_id = c.door_id and not exists (
			select 1 from door_credentials e
			where e.door_id = k.door_id and e.id < k.id and (e.revoked_at is null or e.revoked_at > k.issued_at))
	), c.last_seen_at)
from door_controllers c
order by c.door_id;
