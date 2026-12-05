package command

var Ride = Command{
	Name:  "ride",
	Level: PermLevelGamemasters,
	Build: rideNode,
	Run:   runRide,
}

const (
	rideNotRidingKey      = "commands.ride.not_riding"
	rideAlreadyRidingKey  = "commands.ride.already_riding"
	rideMountFailedKey    = "commands.ride.mount.failure.generic"
	rideCantRidePlayers   = "commands.ride.mount.failure.cant_ride_players"
	rideLoopKey           = "commands.ride.mount.failure.loop"
	rideWrongDimensionKey = "commands.ride.mount.failure.wrong_dimension"
	rideMountSuccessKey   = "commands.ride.mount.success"
	rideDismountDoneKey   = "commands.ride.dismount.success"
)

type Rider interface {
	Entity

	Vehicle() (Entity, bool)

	StartRiding(vehicle Entity) bool

	HasIndirectPassenger(other Entity) bool

	StopRiding()
}

type Related interface {
	Entity

	Relation(name string) []Entity
}

func rideEntityNode(name string, executable bool, children ...*Node) *Node {
	n := entityArg(name, &EntityArg{Single: true}, children...)
	n.Executable = executable
	return n
}

func rideNode() *Node {
	return &Node{
		Type:     NodeLiteral,
		Name:     "ride",
		Required: PermLevelGamemasters,
		Children: []*Node{
			rideEntityNode("target", false,
				&Node{Type: NodeLiteral, Name: "mount", Children: []*Node{
					rideEntityNode("vehicle", true),
				}},
				&Node{Type: NodeLiteral, Name: "dismount", Executable: true},
			),
		},
	}
}

func runRide(src Source, input string, args []string) (int32, error) {
	word, rest := splitTargets(input, args)
	if word == "" || len(rest) == 0 {
		return 1, nil
	}
	found, err := resolveEntities(src, word)
	if err != nil {
		return 0, err
	}
	target := found[0]
	rider, _ := target.(Rider)

	if rest[0] == "dismount" {
		var vehicle Entity
		if rider != nil {
			vehicle, _ = rider.Vehicle()
		}
		if vehicle == nil {
			return 0, refuse(src, rideNotRidingKey, target.DisplayName())
		}
		rider.StopRiding()
		if !wantsFeedback(src) {
			return 1, nil
		}
		return resultOf(1, feedbackToAdmins(src, rideDismountDoneKey, target.DisplayName(), vehicle.DisplayName()))
	}

	vehicleWord, _ := splitTargets(input, rest[1:])
	if vehicleWord == "" {
		return 1, nil
	}
	vehicles, err := resolveEntities(src, vehicleWord)
	if err != nil {
		return 0, err
	}
	vehicle := vehicles[0]
	if rider != nil {
		if current, ok := rider.Vehicle(); ok {
			return 0, refuse(src, rideAlreadyRidingKey, target.DisplayName(), current.DisplayName())
		}
	}
	switch {
	case vehicle.EntityType() == "minecraft:player":
		return 0, refuse(src, rideCantRidePlayers)
	case target.EntityID() == vehicle.EntityID() || rider != nil && rider.HasIndirectPassenger(vehicle):
		return 0, refuse(src, rideLoopKey)
	case target.DimensionName() != vehicle.DimensionName():
		return 0, refuse(src, rideWrongDimensionKey)
	case rider == nil || !rider.StartRiding(vehicle):
		return 0, refuse(src, rideMountFailedKey, target.DisplayName(), vehicle.DisplayName())
	}
	if !wantsFeedback(src) {
		return 1, nil
	}
	return resultOf(1, feedbackToAdmins(src, rideMountSuccessKey, target.DisplayName(), vehicle.DisplayName()))
}
