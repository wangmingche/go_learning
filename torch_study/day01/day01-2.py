import functools

## 被装饰函数yaunxinxi
def my_decorator(func):
    @functools.wraps(func) #复制原函数原信心（__name__,__doc__)
    def wrapper(*args,**kwargs):
        print("before")
        ret = func(*args,**kwargs)
        print("after")
        return ret
    return wrapper

# 外层：接受装饰器参数
def retry(max_time:int):
    #中层：接受被装饰函数
    def decorator(func):
        @functools.wraps(func)
        def wrapper(*args,**kwargs):
            err = None
            for i in range(max_time):
                try:
                    return func(*args,**kwargs)
                except Exception as e:
                    err = e
                    print(f"第{i+1}次调用失败")
            raise err
        return wrapper
    return decorator
                       

@my_decorator
def add(a,b):
    """两数相加"""
    return a+b

# 使用，传入参数 max_times
@retry(max_time=2)
def bad_func():
    raise IOError("网络异常")

# print(add.__name__)
# print(add.__doc__)

## 类装饰器
# 通过 __call__ 魔法方法，实例变成可调用对象

class CountCall:
    def __init__(self,func):
        functools.update_wrapper(self,func)
        self.func= func
        self.cnt = 0
    
    def __call__(self,*args,**kwargs):
        self.cnt +=1
        print(f"调用次数{self.cnt}")
        return self.func(*args,**kwargs)
    

@CountCall
def hello():
    print("hello world") 

hello()
hello()