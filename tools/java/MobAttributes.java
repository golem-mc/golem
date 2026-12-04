import java.lang.reflect.Field;
import java.util.Map;
import net.minecraft.SharedConstants;
import net.minecraft.core.Holder;
import net.minecraft.core.registries.BuiltInRegistries;
import net.minecraft.server.Bootstrap;
import net.minecraft.world.entity.EntityType;
import net.minecraft.world.entity.ai.attributes.Attribute;
import net.minecraft.world.entity.ai.attributes.AttributeSupplier;
import net.minecraft.world.entity.ai.attributes.DefaultAttributes;
import net.minecraft.world.entity.LivingEntity;

public class MobAttributes {
    public static void main(String[] args) throws Exception {
        SharedConstants.tryDetectVersion();
        Bootstrap.bootStrap();
        Field suppliersField = DefaultAttributes.class.getDeclaredField("SUPPLIERS");
        suppliersField.setAccessible(true);
        @SuppressWarnings("unchecked")
        Map<EntityType<? extends LivingEntity>, AttributeSupplier> suppliers =
            (Map<EntityType<? extends LivingEntity>, AttributeSupplier>) suppliersField.get(null);
        for (Map.Entry<EntityType<? extends LivingEntity>, AttributeSupplier> entry : suppliers.entrySet()) {
            EntityType<? extends LivingEntity> type = entry.getKey();
            String typeName = String.valueOf(BuiltInRegistries.ENTITY_TYPE.getKey(type));
            AttributeSupplier supplier = entry.getValue();
            for (Holder<Attribute> attribute : BuiltInRegistries.ATTRIBUTE.listElements().toList()) {
                if (!supplier.hasAttribute(attribute)) {
                    continue;
                }
                double base = supplier.getBaseValue(attribute);
                double fallback = attribute.value().getDefaultValue();
                System.out.printf("ATTR %s %s %s %s%n", typeName, attribute.getRegisteredName(), base, fallback);
            }
        }
    }
}
