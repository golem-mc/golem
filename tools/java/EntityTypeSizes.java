import net.minecraft.SharedConstants;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.entity.EntityType;

public class EntityTypeSizes {
    public static void main(String[] args) {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        for (EntityType<?> type : BuiltInRegistries.ENTITY_TYPE) {
            var dimensions = type.getDimensions();
            System.out.println("ENTITYTYPE " + BuiltInRegistries.ENTITY_TYPE.getKey(type)
                    + " " + dimensions.width() + " " + dimensions.height() + " " + dimensions.eyeHeight()
                    + " " + type.clientTrackingRange() + " " + type.updateInterval()
                    + " " + type.fireImmune());
        }
    }
}
