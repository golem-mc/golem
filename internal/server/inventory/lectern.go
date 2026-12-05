package inventory

const (
	LecternButtonPrevPage = 1
	LecternButtonNextPage = 2
	LecternButtonTakeBook = 3
	LecternButtonPageJump = 100
)

type LecternAction int

const (
	LecternNothing LecternAction = iota
	LecternTurn
	LecternTake
)

func LecternPress(button int32, page int, mayBuild bool) (target int, action LecternAction) {
	switch {
	case button >= LecternButtonPageJump:
		return int(button - LecternButtonPageJump), LecternTurn
	case button == LecternButtonNextPage:
		return page + 1, LecternTurn
	case button == LecternButtonPrevPage:
		return page - 1, LecternTurn
	case button == LecternButtonTakeBook && mayBuild:
		return page, LecternTake
	}
	return page, LecternNothing
}
