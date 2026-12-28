package player

import "time"

// fightTime is how long after a fight the player still counts as fighting.
const fightTime = 10 * time.Second

// Fighting reports whether the player hit something or was hit in the last seconds.
func (p *Player) Fighting() bool { return time.Since(p.fought) < fightTime }
