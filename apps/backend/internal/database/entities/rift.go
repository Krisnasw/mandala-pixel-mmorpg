package entities

// RiftRow is one line of the Endless Rift's weekly ladder or the Daily Rift's board: V is the floor or the
// waves, Secs the time it took, Party the size of the party the climb was made in.
type RiftRow struct {
	Rank  int64  `db:"rk"`
	ID    int64  `db:"id"`
	Name  string `db:"name"`
	Job   string `db:"job"`
	Stage int16  `db:"stage"`
	V     int64  `db:"v"`
	Secs  int64  `db:"secs"`
	Party int64  `db:"party"`
}
