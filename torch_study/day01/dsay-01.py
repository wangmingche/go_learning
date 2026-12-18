"""
python 装饰器

"""

def my_decorator(func):
    # ==========函数执行前：增强逻辑=========
    def wrapper(*args,**kwargs):
        print("调用函数之前")

        #执行原函数
        result = func(*args,**kwargs)
        ### =============函数执行后：增强逻辑====
        print("调用函数之后")
        return result
    return wrapper


# 使用语法糖
@my_decorator
def add(a,b):
    return a+b

if __name__=="__main__":
        res=add(1,2)
        # 打印出来修丢失了 add,变成了warapper
        # 如何解决这个丢失问题呢？
        print(add.__name__)
        print(res)

