package rules

import "github.com/golem-mc/golem/registry"

var gameMasterBlocks = registry.BlocksOf(func(b registry.Block) bool {
	switch b {
	case registry.BlockCommandBlock, registry.BlockChainCommandBlock, registry.BlockRepeatingCommandBlock,
		registry.BlockStructureBlock, registry.BlockJigsaw, registry.BlockTestBlock, registry.BlockTestInstanceBlock:
		return true
	}
	return false
})

func IsGameMasterBlock(b registry.Block) bool {
	return gameMasterBlocks[b]
}

func OpensGameMasterScreen(b registry.Block) bool {
	return IsGameMasterBlock(b)
}
